package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/spf13/cobra"

	"ankra/internal/client"
)

// deployDatabaseSetupRequiredMarker is the sentence the platform's deploy
// refusal carries when the application deploys a CloudNativePG database, the
// cluster has no operator for it, and the deploy did not consent to set it up
// (error_code database_setup_required, cluster#7255). Deploying again with
// prepare_database installs the operator first.
const deployDatabaseSetupRequiredMarker = "Nothing was deployed. Deploy again with Set up the database"

// deployDatabaseIsTerminal reports whether the deploy may ask the person at the
// terminal; tests replace it.
var deployDatabaseIsTerminal = onboardIsTerminal

// isDeployDatabaseSetupRequired reports the platform's refusal that asks for
// consent to set the application's database operator up.
func isDeployDatabaseSetupRequired(deployError error) bool {
	var unexpected *client.UnexpectedResponseError
	return errors.As(deployError, &unexpected) &&
		unexpected.StatusCode == http.StatusConflict &&
		strings.Contains(unexpected.Error(), postgresOperatorRefusalTitle) &&
		strings.Contains(unexpected.Error(), deployDatabaseSetupRequiredMarker)
}

// deployAfterDatabaseConsent answers the consent refusal. At a terminal it
// asks once and, on yes, deploys again with the consent, which installs the
// CloudNativePG operator on the cluster before the deploy. Anywhere else it
// changes nothing and names the flag, so a script never installs anything on
// a cluster it did not ask for.
func deployAfterDatabaseConsent(command *cobra.Command, applicationID string,
	deployRequest client.DeployApplicationRequest, refusal error) (json.RawMessage, error) {
	input := command.InOrStdin()
	output := command.ErrOrStderr()
	if !deployDatabaseIsTerminal(input) || !deployDatabaseIsTerminal(output) {
		return nil, fmt.Errorf("%w - re-run with --set-up-database to let Ankra install it on the cluster first", refusal)
	}
	_, _ = fmt.Fprintln(output, refusal.Error())
	if confirmError := confirmPrompt(input, output,
		"Install the CloudNativePG operator on this cluster and deploy? [y/N] ", false); confirmError != nil {
		return nil, confirmError
	}
	deployRequest.PrepareDatabase = true
	return apiClient.DeployApplication(command.Context(), applicationID, deployRequest)
}
