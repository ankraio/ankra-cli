package cmd

import (
	"strings"
	"testing"

	"ankra/internal/client"

	"github.com/spf13/pflag"
)

const objectStorageStdinSecretKey = "stdin-secret-key-value"

// pipeObjectStorageSecretKey pipes stdin into the vault and bucket commands
// and clears --secret-access-key-stdin on all three, now and when the test
// ends; the commands' own reset helpers predate the flag.
func pipeObjectStorageSecretKey(t *testing.T, stdin string) {
	t.Helper()
	reset := func() {
		for _, flags := range []*pflag.FlagSet{backupVaultsCreateCmd.Flags(), backupVaultsProvisionCmd.Flags(), bucketCreateCmd.Flags()} {
			_ = flags.Set("secret-access-key-stdin", "false")
			flags.Lookup("secret-access-key-stdin").Changed = false
		}
	}
	reset()
	rootCmd.SetIn(strings.NewReader(stdin))
	t.Cleanup(func() {
		reset()
		rootCmd.SetIn(nil)
	})
}

func TestBackupVaultsCreateReadsTheSecretKeyFromStdin(t *testing.T) {
	mock := &backupVaultsMock{createdVault: &client.BackupVault{
		ID: backupVaultTestID, Name: "offsite", Provider: "other", Status: "ready"}}
	setMockClient(t, mock)
	resetBackupVaultsFlags(t)
	pipeObjectStorageSecretKey(t, objectStorageStdinSecretKey+"\n")

	var commandOutput string
	var executeError error
	stdout := captureStdout(t, func() {
		commandOutput, executeError = executeCommand("backup", "vaults", "create", "offsite",
			"--endpoint", "https://s3.example.com", "--bucket", "cluster-backups",
			"--access-key-id", "AKIA123", "--secret-access-key-stdin")
	})
	if executeError != nil {
		t.Fatalf("create failed: %v", executeError)
	}
	if mock.created == nil || mock.created.AccessKeyID != "AKIA123" || mock.created.SecretAccessKey != objectStorageStdinSecretKey {
		t.Fatalf("request = %+v, want the secret key piped on stdin", mock.created)
	}
	if strings.Contains(stdout+commandOutput, objectStorageStdinSecretKey) {
		t.Errorf("the secret key must never be printed back:\n%s%s", stdout, commandOutput)
	}
}

func TestBackupVaultsProvisionReadsTheHetznerSecretKeyFromStdin(t *testing.T) {
	mock := &backupVaultsMock{credentials: provisionCredentials(), provisionedVault: provisioningVault("hz", "hetzner")}
	setMockClient(t, mock)
	resetBackupVaultsProvisionFlags(t)
	pipeObjectStorageSecretKey(t, objectStorageStdinSecretKey+"\n")

	var executeError error
	_ = captureStdout(t, func() {
		_, executeError = executeCommand("backup", "vaults", "provision", "hz",
			"--credential", "hetzner-main", "--region", "fsn1",
			"--access-key-id", "HZKEY", "--secret-access-key-stdin")
	})
	if executeError != nil {
		t.Fatalf("provision failed: %v", executeError)
	}
	if mock.provisioned == nil || mock.provisioned.AccessKeyID != "HZKEY" || mock.provisioned.SecretAccessKey != objectStorageStdinSecretKey {
		t.Fatalf("request = %+v, want the secret key piped on stdin", mock.provisioned)
	}
}

func TestBucketCreateReadsTheHetznerSecretKeyFromStdin(t *testing.T) {
	mock := &bucketsMock{
		credentials:   []client.Credential{{ID: "cred-hz", Name: "hetzner-main", Provider: "hetzner"}},
		createdBucket: &client.ObjectStorageBucket{ID: bucketTestID, Name: "registry", Provider: "hetzner", Status: "provisioning"},
	}
	setMockClient(t, mock)
	resetBucketFlags(t)
	pipeObjectStorageSecretKey(t, objectStorageStdinSecretKey+"\n")

	var executeError error
	_ = captureStdout(t, func() {
		_, executeError = executeCommand("bucket", "create", "registry", "--access-key-id", "HZKEY", "--secret-access-key-stdin")
	})
	if executeError != nil {
		t.Fatalf("create failed: %v", executeError)
	}
	if mock.created == nil || mock.created.AccessKeyID != "HZKEY" || mock.created.SecretAccessKey != objectStorageStdinSecretKey {
		t.Fatalf("request = %+v, want the secret key piped on stdin", mock.created)
	}
}

// Every refusal of the piped secret key happens before anything is sent.
func TestObjectStorageSecretKeyStdinRefusals(t *testing.T) {
	for name, testCase := range map[string]struct {
		stdin string
		flags []string
		want  string
	}{
		"nothing piped":        {"", []string{"--access-key-id", "HZKEY", "--secret-access-key-stdin"}, "no secret access key was read from stdin"},
		"no access key id":     {"secret\n", []string{"--secret-access-key-stdin"}, "needs --access-key-id"},
		"the key on both ways": {"secret\n", []string{"--access-key-id", "HZKEY", "--secret-access-key", "other", "--secret-access-key-stdin"}, "pass one"},
	} {
		t.Run(name, func(t *testing.T) {
			vaultsMock := &backupVaultsMock{credentials: provisionCredentials()}
			setMockClient(t, vaultsMock)
			resetBackupVaultsFlags(t)
			resetBackupVaultsProvisionFlags(t)
			pipeObjectStorageSecretKey(t, testCase.stdin)

			_, createError := executeCommand(append([]string{"backup", "vaults", "create", "offsite",
				"--endpoint", "https://s3.example.com", "--bucket", "cluster-backups"}, testCase.flags...)...)
			if createError == nil || exitCodeFor(createError) != exitUsage || !strings.Contains(createError.Error(), testCase.want) {
				t.Errorf("vaults create error = %v, want a usage error saying %q", createError, testCase.want)
			}
			resetBackupVaultsFlags(t)
			pipeObjectStorageSecretKey(t, testCase.stdin)

			_, provisionError := executeCommand(append([]string{"backup", "vaults", "provision", "hz",
				"--credential", "hetzner-main", "--region", "fsn1"}, testCase.flags...)...)
			if provisionError == nil || exitCodeFor(provisionError) != exitUsage || !strings.Contains(provisionError.Error(), testCase.want) {
				t.Errorf("vaults provision error = %v, want a usage error saying %q", provisionError, testCase.want)
			}
			if vaultsMock.created != nil || vaultsMock.provisioned != nil {
				t.Errorf("a refused secret key still reached the platform: %+v %+v", vaultsMock.created, vaultsMock.provisioned)
			}

			bucketMock := &bucketsMock{credentials: []client.Credential{{ID: "cred-hz", Name: "hetzner-main", Provider: "hetzner"}}}
			setMockClient(t, bucketMock)
			resetBucketFlags(t)
			pipeObjectStorageSecretKey(t, testCase.stdin)

			_, bucketError := executeCommand(append([]string{"bucket", "create", "registry"}, testCase.flags...)...)
			if bucketError == nil || exitCodeFor(bucketError) != exitUsage || !strings.Contains(bucketError.Error(), testCase.want) {
				t.Errorf("bucket create error = %v, want a usage error saying %q", bucketError, testCase.want)
			}
			if bucketMock.created != nil {
				t.Errorf("a refused secret key still reached the platform: %+v", bucketMock.created)
			}
		})
	}
}
