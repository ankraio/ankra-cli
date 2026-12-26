package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"

	"ankra/internal/client"
)

func newHelmAddonCertificationsCommand() *cobra.Command {
	return newOperationCommand(operationCommand{
		use:   "certifications",
		short: "Show which add-ons Ankra has certified, and what each one still lacks",
		long: `Show which of the add-ons Ankra curates are certified, and the criteria each
one still lacks. A criterion nobody has recorded a check of is listed as not
checked yet. -o json carries every criterion with its evidence and the chart
versions it was checked on.`,
		example:   "  ankra helm addon-catalog certifications\n  ankra helm addon-catalog certifications -o json",
		arguments: cobra.NoArgs,
		invoke: func(command *cobra.Command, _ []string) (json.RawMessage, error) {
			document, readError := apiClient.ListHelmAddonCertifications(command.Context())
			var unexpected *client.UnexpectedResponseError
			if errors.As(readError, &unexpected) && unexpected.StatusCode == http.StatusNotFound {
				return nil, withExitCode(exitNotFound, errors.New("add-on certifications are not open to this organisation yet"))
			}
			if readError != nil {
				return nil, fmt.Errorf("reading the add-on certifications: %w", readError)
			}
			return document, nil
		},
		human: func(out io.Writer, document json.RawMessage) error {
			var certifications struct {
				RequiredCriteria []struct {
					Key   string `json:"key"`
					Title string `json:"title"`
				} `json:"required_criteria"`
				Result []struct {
					Name        string `json:"name"`
					IsCertified bool   `json:"is_certified"`
					Criteria    []struct {
						Key   string `json:"key"`
						IsMet bool   `json:"is_met"`
					} `json:"criteria"`
					VerifiedAt *string `json:"verified_at"`
				} `json:"result"`
			}
			if decodeError := decodeDocument(document, &certifications); decodeError != nil {
				return decodeError
			}
			if len(certifications.Result) == 0 {
				_, _ = fmt.Fprintln(out, "No add-on has a certification record yet.")
				return nil
			}
			rows := make([]table.Row, 0, len(certifications.Result))
			for _, addon := range certifications.Result {
				met := map[string]bool{}
				for _, criterion := range addon.Criteria {
					met[criterion.Key] = criterion.IsMet
				}
				missing, notChecked := []string{}, []string{}
				for _, criterion := range certifications.RequiredCriteria {
					isMet, isRecorded := met[criterion.Key]
					switch {
					case !isRecorded:
						notChecked = append(notChecked, criterion.Title)
					case !isMet:
						missing = append(missing, criterion.Title)
					}
				}
				certified := "no"
				if addon.IsCertified {
					certified = "yes"
				}
				rows = append(rows, table.Row{addon.Name, certified, orDash(strings.Join(missing, ", ")),
					orDash(strings.Join(notChecked, ", ")), applicationAlertMoment(orDash(stringValue(addon.VerifiedAt)))})
			}
			renderRoundedTable(out, table.Row{"Add-on", "Certified", "Still lacks", "Not checked yet", "Checked"}, rows)
			return nil
		},
	})
}

func init() {
	helmAddonCatalogCmd.AddCommand(newHelmAddonCertificationsCommand())
}
