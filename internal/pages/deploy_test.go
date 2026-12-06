package pages

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ankra/internal/client"
	"ankra/internal/pages/pagestest"
)

func writeSite(t *testing.T, files map[string]string) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "docs")
	for name, content := range files {
		target := filepath.Join(root, filepath.FromSlash(name))
		if mkdirError := os.MkdirAll(filepath.Dir(target), 0o755); mkdirError != nil {
			t.Fatal(mkdirError)
		}
		if writeError := os.WriteFile(target, []byte(content), 0o600); writeError != nil {
			t.Fatal(writeError)
		}
	}
	return root
}

func collectSite(t *testing.T, source string) *Bundle {
	t.Helper()
	bundle, collectError := Collect(source, Limits{})
	if collectError != nil {
		t.Fatalf("collect %s: %v", source, collectError)
	}
	t.Cleanup(func() { _ = bundle.Close() })
	return bundle
}

func newAPI(fake *pagestest.Server) *client.Client {
	return client.New(pagestest.Token, fake.URL)
}

// manifestLimits make every site too large for one request, so a deploy
// takes the manifest path.
func manifestLimits() Limits {
	limits := DefaultLimits()
	limits.InlineArchiveBytes = 1
	return limits
}

func deploy(t *testing.T, fake *pagestest.Server, bundle *Bundle, options Options) (*Result, error) {
	t.Helper()
	if options.Site == "" {
		options.Site = "docs"
	}
	progress := new(bytes.Buffer)
	options.Progress = progress
	concurrency := options.UploadConcurrency
	if concurrency < 1 {
		concurrency = DefaultUploadConcurrency
	}
	result, deployError := Deploy(context.Background(), newAPI(fake), client.NewPagesUploader(concurrency), bundle, options)
	if violations := fake.Violations(); len(violations) > 0 {
		t.Errorf("protocol violations: %v", violations)
	}
	return result, deployError
}

func TestDeploySendsASmallSiteAsOneGzippedArchiveRequest(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	root := writeSite(t, map[string]string{
		"index.html":    "<h1>docs</h1>",
		"assets/app.js": "console.log(1)",
		".git/config":   "[core]",
		".DS_Store":     "junk",
	})
	bundle := collectSite(t, root)

	result, deployError := deploy(t, fake, bundle, Options{})
	if deployError != nil {
		t.Fatalf("deploy: %v", deployError)
	}
	if requests := fake.Requests(); !slices.Equal(requests, []string{"POST /api/v1/org/pages/sites/docs/deploy?source=cli"}) {
		t.Fatalf("requests = %v, want the one archive request", requests)
	}
	if result.Method != MethodArchive || result.CreatedSite || result.ArchiveBytes == 0 {
		t.Errorf("result = %+v", result)
	}
	if result.Deployment.URL != "https://docs."+pagestest.Domain || result.Deployment.Status != client.PagesDeploymentReady {
		t.Errorf("deployment = %+v", result.Deployment)
	}
	deployed := fake.DeployedFiles(result.Deployment.ID)
	want := map[string]string{"index.html": pagestest.Hash([]byte("<h1>docs</h1>")),
		"assets/app.js": pagestest.Hash([]byte("console.log(1)"))}
	if len(deployed) != len(want) || deployed["index.html"] != want["index.html"] || deployed["assets/app.js"] != want["assets/app.js"] {
		t.Errorf("deployed %v, want %v", deployed, want)
	}
	if !slices.Equal(bundle.Skipped, []string{".DS_Store", ".git/"}) {
		t.Errorf("skipped = %v", bundle.Skipped)
	}
}

func TestDeployCreatesTheSiteWhenItDoesNotExistAndSendsAgain(t *testing.T) {
	fake := pagestest.New(t)
	bundle := collectSite(t, writeSite(t, map[string]string{"index.html": "hello"}))

	result, deployError := deploy(t, fake, bundle, Options{Alias: "preview"})
	if deployError != nil {
		t.Fatalf("deploy: %v", deployError)
	}
	want := []string{
		"POST /api/v1/org/pages/sites/docs/deploy?alias=preview&source=cli",
		"POST /api/v1/org/pages/sites",
		"POST /api/v1/org/pages/sites/docs/deploy?alias=preview&source=cli",
	}
	if requests := fake.Requests(); !slices.Equal(requests, want) {
		t.Fatalf("requests = %v, want %v", requests, want)
	}
	if !result.CreatedSite || !fake.HasSite("docs") || fake.AliasTarget("docs", "preview") != result.Deployment.ID {
		t.Errorf("result %+v; site created %v", result, fake.HasSite("docs"))
	}
	if result.Deployment.URL != "https://preview--docs."+pagestest.Domain {
		t.Errorf("url = %q", result.Deployment.URL)
	}
}

func TestDeployRefusesANameAnotherOrganisationHolds(t *testing.T) {
	fake := pagestest.New(t)
	fake.TakeName("docs")
	bundle := collectSite(t, writeSite(t, map[string]string{"index.html": "hello"}))

	_, deployError := deploy(t, fake, bundle, Options{})
	if !client.IsPagesError(deployError, client.PagesCodeSiteNameTaken) {
		t.Fatalf("deploy error = %v, want the name-taken refusal", deployError)
	}
}

func TestDeployTakesTheManifestPathAndUploadsOnlyWhatTheOrganisationLacks(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	held := "body { color: black }"
	fake.HoldBlob([]byte(held))
	files := map[string]string{
		"index.html":     "<h1>a larger site</h1>",
		"about.html":     "<h1>about</h1>",
		"style.css":      held,
		"copy/style.css": held,
		"empty.txt":      "",
	}
	bundle := collectSite(t, writeSite(t, files))

	result, deployError := deploy(t, fake, bundle, Options{Limits: manifestLimits()})
	if deployError != nil {
		t.Fatalf("deploy: %v", deployError)
	}
	if result.Method != MethodManifest || result.UploadedFiles != 2 {
		t.Fatalf("result = %+v, want a manifest deploy that uploaded the 2 files the organisation lacked", result)
	}
	uploads := fake.Uploads()
	slices.Sort(uploads)
	wantUploads := []string{pagestest.Hash([]byte(files["index.html"])), pagestest.Hash([]byte(files["about.html"]))}
	slices.Sort(wantUploads)
	if !slices.Equal(uploads, wantUploads) {
		t.Errorf("uploaded %v, want only %v", uploads, wantUploads)
	}
	requests := fake.Requests()
	if requests[0] != "POST /api/v1/org/pages/sites/docs/deployments" ||
		requests[len(requests)-1] != "POST /api/v1/org/pages/sites/docs/deployments/"+result.Deployment.ID+"/finalize" {
		t.Errorf("requests = %v, want create, the uploads, finalize", requests)
	}
	if result.Deployment.Status != client.PagesDeploymentReady || fake.AliasTarget("docs", "production") != result.Deployment.ID {
		t.Errorf("deployment = %+v", result.Deployment)
	}
	if deployed := fake.DeployedFiles(result.Deployment.ID); len(deployed) != len(files) {
		t.Errorf("deployed %d files, want %d: %v", len(deployed), len(files), deployed)
	}
}

// A manifest deploy of many new files is bound by rounds of uploads, so it
// sends as many at once as its concurrency allows, and never more
// (ankra-pwj130.73).
func TestDeployUploadsAsManyFilesAtOnceAsItsConcurrencyAndNoMore(t *testing.T) {
	for _, test := range []struct {
		name              string
		uploadConcurrency int
		wantAtOnce        int
	}{
		{name: "the default", uploadConcurrency: 0, wantAtOnce: DefaultUploadConcurrency},
		{name: "a lower bound", uploadConcurrency: 3, wantAtOnce: 3},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := pagestest.New(t)
			fake.AddSite("docs")
			files := map[string]string{}
			for index := range 3 * test.wantAtOnce {
				files[fmt.Sprintf("pages/page-%02d.html", index)] = fmt.Sprintf("<h1>page %d</h1>", index)
			}
			fake.HoldUploadsUntil(test.wantAtOnce)
			bundle := collectSite(t, writeSite(t, files))

			result, deployError := deploy(t, fake, bundle,
				Options{Limits: manifestLimits(), UploadConcurrency: test.uploadConcurrency})
			if deployError != nil {
				t.Fatalf("deploy: %v", deployError)
			}
			if result.UploadedFiles != len(files) || result.Deployment.Status != client.PagesDeploymentReady {
				t.Errorf("result = %+v, want all %d files uploaded and the deployment ready", result, len(files))
			}
			if peak := fake.PeakUploads(); peak != test.wantAtOnce {
				t.Errorf("the store had at most %d uploads in flight at once, want %d", peak, test.wantAtOnce)
			}
		})
	}
}

func TestDeployOfFilesTheOrganisationHoldsIsOneManifestRequest(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	fake.HoldBlob([]byte("<h1>same</h1>"))
	bundle := collectSite(t, writeSite(t, map[string]string{"index.html": "<h1>same</h1>"}))

	result, deployError := deploy(t, fake, bundle, Options{Limits: manifestLimits()})
	if deployError != nil {
		t.Fatalf("deploy: %v", deployError)
	}
	if requests := fake.Requests(); !slices.Equal(requests, []string{"POST /api/v1/org/pages/sites/docs/deployments"}) {
		t.Errorf("requests = %v, want the manifest alone", requests)
	}
	if result.UploadedFiles != 0 || result.Deployment.Status != client.PagesDeploymentReady {
		t.Errorf("result = %+v", result)
	}
}

func TestDeployUploadsAgainWhatTheFinalizeStillMisses(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	lost := "<h1>lost on the first try</h1>"
	fake.LoseUploads([]byte(lost), 1)
	bundle := collectSite(t, writeSite(t, map[string]string{"index.html": lost, "kept.html": "<h1>kept</h1>"}))

	result, deployError := deploy(t, fake, bundle, Options{Limits: manifestLimits()})
	if deployError != nil {
		t.Fatalf("deploy: %v", deployError)
	}
	lostHash := pagestest.Hash([]byte(lost))
	timesUploaded := 0
	for _, hash := range fake.Uploads() {
		if hash == lostHash {
			timesUploaded++
		}
	}
	finalizes := 0
	for _, request := range fake.Requests() {
		if strings.HasSuffix(request, "/finalize") {
			finalizes++
		}
	}
	if timesUploaded != 2 || finalizes != 2 || len(fake.Uploads()) != 3 {
		t.Errorf("uploaded the lost file %d times with %d finalizes (uploads %v), want it again once after the 409",
			timesUploaded, finalizes, fake.Uploads())
	}
	if result.Deployment.Status != client.PagesDeploymentReady {
		t.Errorf("deployment = %+v", result.Deployment)
	}
}

func TestDeployAnswersTheMissingUploadsRefusalWhenTheRetryIsLostToo(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	lost := "<h1>never arrives</h1>"
	fake.LoseUploads([]byte(lost), 2)
	bundle := collectSite(t, writeSite(t, map[string]string{"index.html": lost}))

	_, deployError := deploy(t, fake, bundle, Options{Limits: manifestLimits()})
	pagesError, isPagesError := client.AsPagesError(deployError)
	if !isPagesError || pagesError.Code != client.PagesCodeUploadsMissing ||
		!slices.Equal(pagesError.MissingSHA256, []string{pagestest.Hash([]byte(lost))}) {
		t.Fatalf("deploy error = %#v, want the uploads-missing refusal naming the file", deployError)
	}
}

func TestDeployRefusesASiteOverTheLimitsBeforeSendingAnything(t *testing.T) {
	root := writeSite(t, map[string]string{"index.html": "0123456789", "big.bin": "0123456789abcdef"})
	limits := DefaultLimits()
	limits.FileBytes = 12
	if _, collectError := Collect(root, limits); collectError == nil || !strings.Contains(collectError.Error(), "big.bin") {
		t.Fatalf("collect error = %v, want the file over the limit named", collectError)
	}
	limits = DefaultLimits()
	limits.FilesPerDeployment = 1
	if _, collectError := Collect(root, limits); collectError == nil || !strings.Contains(collectError.Error(), "at most 1 files") {
		t.Fatalf("collect error = %v, want the file count refused", collectError)
	}
}
