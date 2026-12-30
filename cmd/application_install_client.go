package cmd

import (
	"context"
	"encoding/json"

	"ankra/internal/client"
)

// deployFileInstallAPIClient is the part of APIClient that only 'ankra
// application install' uses.
type deployFileInstallAPIClient interface {
	ImportDeployFileInstall(ctx context.Context, request client.DeployFileImportRequest) (json.RawMessage, error)
	GetStackProfileDocument(ctx context.Context, profileID string) (json.RawMessage, error)
}
