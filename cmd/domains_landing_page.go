package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
)

const domainLandingLogoLimit = 256 * 1024

type domainLandingButton struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

// domainLandingSettings is what a write sends: every setting but the logo.
type domainLandingSettings struct {
	Mode           string                `json:"mode"`
	Headline       string                `json:"headline"`
	Paragraph      string                `json:"paragraph"`
	Buttons        []domainLandingButton `json:"buttons"`
	Accent         *string               `json:"accent"`
	PoweredByAnkra bool                  `json:"powered_by_ankra"`
	PagesSite      *string               `json:"pages_site"`
}

func newDomainsLandingPageCommand() *cobra.Command {
	landingPageCommand := &cobra.Command{
		Use:   "landing-page",
		Short: "Show and change what your organisation's domains show by default",
		Long: `Show and change the page your organisation's domains show until an application
answers on them. 'ankra domains set' changes it for one domain.`,
	}
	landingPageCommand.AddCommand(newDomainLandingGetCommand(), newDomainLandingSetCommand(), newDomainLandingPreviewCommand(), newDomainLandingLogoCommand())
	return landingPageCommand
}

func printDomainLandingSettings(out io.Writer, document json.RawMessage) error {
	var answer struct {
		Settings struct {
			domainLandingSettings
			Logo *struct {
				ContentType string `json:"content_type"`
			} `json:"logo"`
		} `json:"settings"`
	}
	if decodeError := decodeDocument(document, &answer); decodeError != nil {
		return decodeError
	}
	settings := answer.Settings
	logo := "none"
	if settings.Logo != nil {
		logo = settings.Logo.ContentType
	}
	_, _ = fmt.Fprintf(out, "Mode:              %s\nHeadline:          %s\nParagraph:         %s\n", orDash(settings.Mode), orDash(settings.Headline), orDash(settings.Paragraph))
	for _, button := range settings.Buttons {
		_, _ = fmt.Fprintf(out, "Button:            %s (%s)\n", button.Label, button.URL)
	}
	_, _ = fmt.Fprintf(out, "Accent colour:     %s\nPages site:        %s\nLogo:              %s\nPowered by Ankra:  %s\n",
		orDash(stringValue(settings.Accent)), orDash(stringValue(settings.PagesSite)), logo, yesOrNo(settings.PoweredByAnkra))
	return nil
}

func newDomainLandingGetCommand() *cobra.Command {
	return newOperationCommand(operationCommand{
		use:       "get",
		short:     "Show the default landing page of your organisation's domains",
		example:   "  ankra domains landing-page get",
		arguments: cobra.NoArgs,
		invoke: func(command *cobra.Command, arguments []string) (json.RawMessage, error) {
			return apiClient.GetDomainLandingPage(command.Context())
		},
		human: printDomainLandingSettings,
	})
}

func registerDomainLandingFlags(command *cobra.Command) {
	flags := command.Flags()
	flags.String("mode", "", "ankra (Ankra's own page), custom (the settings below), pages (an Ankra Pages site) or off")
	flags.String("headline", "", "The headline of a custom page")
	flags.String("paragraph", "", "The text below the headline")
	flags.StringArray("button", nil, "A button, as \"Label=https://address\" (repeatable; replaces the ones there are)")
	flags.Bool("clear-buttons", false, "Take every button off")
	flags.String("accent", "", "The accent colour, such as #1f4fd8 (empty for the default)")
	flags.Bool("powered-by-ankra", true, "Show \"Powered by Ankra\"")
	flags.String("pages-site", "", "The Ankra Pages site the pages mode shows (empty for none)")
	command.MarkFlagsMutuallyExclusive("button", "clear-buttons")
}

var domainLandingFlagNames = []string{"mode", "headline", "paragraph", "button", "clear-buttons", "accent", "powered-by-ankra", "pages-site"}

func hasDomainLandingFlag(command *cobra.Command) bool {
	for _, name := range domainLandingFlagNames {
		if command.Flags().Changed(name) {
			return true
		}
	}
	return false
}

// domainLandingSettingsWithFlags reads the stored settings and lays the flags
// over them, because a write replaces them all.
func domainLandingSettingsWithFlags(command *cobra.Command) (json.RawMessage, error) {
	flags := command.Flags()
	buttons, buttonsError := domainLandingButtons(command)
	if buttonsError != nil {
		return nil, buttonsError
	}
	document, readError := apiClient.GetDomainLandingPage(command.Context())
	if readError != nil {
		return nil, fmt.Errorf("reading the landing page: %w", readError)
	}
	var answer struct {
		Settings domainLandingSettings `json:"settings"`
	}
	if decodeError := decodeDocument(document, &answer); decodeError != nil {
		return nil, decodeError
	}
	settings := answer.Settings
	if settings.Mode == "" {
		return nil, errors.New("reading the landing page: the answer does not say what is stored, and a change replaces every setting, so nothing was changed")
	}
	for name, target := range map[string]*string{"mode": &settings.Mode, "headline": &settings.Headline, "paragraph": &settings.Paragraph} {
		if flags.Changed(name) {
			*target, _ = flags.GetString(name)
		}
	}
	for name, target := range map[string]**string{"accent": &settings.Accent, "pages-site": &settings.PagesSite} {
		if flags.Changed(name) {
			value, _ := flags.GetString(name)
			*target = nil
			if value = strings.TrimSpace(value); value != "" {
				*target = &value
			}
		}
	}
	if flags.Changed("powered-by-ankra") {
		settings.PoweredByAnkra, _ = flags.GetBool("powered-by-ankra")
	}
	if flags.Changed("button") || flags.Changed("clear-buttons") {
		settings.Buttons = buttons
	}
	if settings.Buttons == nil {
		settings.Buttons = []domainLandingButton{}
	}
	encoded, encodeError := json.Marshal(settings)
	if encodeError != nil {
		return nil, fmt.Errorf("encoding the landing page: %w", encodeError)
	}
	return encoded, nil
}

func domainLandingButtons(command *cobra.Command) ([]domainLandingButton, error) {
	values, _ := command.Flags().GetStringArray("button")
	buttons := make([]domainLandingButton, 0, len(values))
	for _, value := range values {
		label, address, hasAddress := strings.Cut(value, "=")
		label, address = strings.TrimSpace(label), strings.TrimSpace(address)
		if !hasAddress || label == "" || !strings.HasPrefix(address, "https://") {
			return nil, withExitCode(exitUsage, fmt.Errorf("--button takes \"Label=https://address\", not %q", value))
		}
		buttons = append(buttons, domainLandingButton{Label: label, URL: address})
	}
	return buttons, nil
}

// domainLandingWriteAnswer is domainWriteAnswer for a change that answers the
// stored settings.
func domainLandingWriteAnswer(document json.RawMessage, writeError error, action string) (json.RawMessage, error) {
	var stored struct {
		Settings domainLandingSettings `json:"settings"`
	}
	return domainWriteAnswer(document, writeError, action, domainLandingPageCheck, &stored, func() bool { return stored.Settings.Mode != "" })
}

func newDomainLandingSetCommand() *cobra.Command {
	command := newOperationCommand(operationCommand{
		use:   "set",
		short: "Change the default landing page of your organisation's domains",
		long: `Change the default landing page of your organisation's domains. A flag you leave
out keeps its value. Every domain that follows the organisation shows the change;
'ankra domains landing-page preview' takes the same flags and changes nothing.`,
		example: `  ankra domains landing-page set --mode custom --headline "Coming soon" --button "Contact=https://northstar.example/contact"
  ankra domains landing-page set --mode ankra`,
		arguments: cobra.NoArgs,
		invoke: func(command *cobra.Command, arguments []string) (json.RawMessage, error) {
			if !hasDomainLandingFlag(command) {
				return nil, withExitCode(exitUsage, errors.New("nothing to change: pass --mode, --headline or another setting"))
			}
			settings, settingsError := domainLandingSettingsWithFlags(command)
			if settingsError != nil {
				return nil, settingsError
			}
			document, setError := apiClient.SetDomainLandingPage(command.Context(), settings)
			return domainLandingWriteAnswer(document, setError, "changing the landing page")
		},
		human: printDomainLandingSettings,
	})
	registerDomainLandingFlags(command)
	return command
}

func newDomainLandingPreviewCommand() *cobra.Command {
	command := newOperationCommand(operationCommand{
		use:   "preview <domain>",
		short: "Get a short-lived address that shows a domain's landing page",
		long: `Get a short-lived address that shows a domain's landing page as it is stored, or
as the flags would make it. Nothing is changed.`,
		example:   `  ankra domains landing-page preview northstar.dev --mode custom --headline "Coming soon"`,
		arguments: cobra.ExactArgs(1),
		invoke: func(command *cobra.Command, arguments []string) (json.RawMessage, error) {
			reference, referenceError := requiredArgument(arguments, 0, "the domain")
			if referenceError != nil {
				return nil, referenceError
			}
			domain, findError := findPurchasedDomain(command, reference)
			if findError != nil {
				return nil, findError
			}
			var settings json.RawMessage
			if hasDomainLandingFlag(command) {
				drafted, settingsError := domainLandingSettingsWithFlags(command)
				if settingsError != nil {
					return nil, settingsError
				}
				settings = drafted
			}
			return apiClient.PreviewDomainLandingPage(command.Context(), domain.ID, settings)
		},
		human: func(out io.Writer, document json.RawMessage) error {
			var answer struct {
				Preview struct {
					PreviewURL string `json:"preview_url"`
					ExpiresAt  string `json:"expires_at"`
				} `json:"preview"`
			}
			if decodeError := decodeDocument(document, &answer); decodeError != nil {
				return decodeError
			}
			_, _ = fmt.Fprintf(out, "%s\nIt works until %s.\n", answer.Preview.PreviewURL, answer.Preview.ExpiresAt)
			return nil
		},
	})
	registerDomainLandingFlags(command)
	return command
}

func newDomainLandingLogoCommand() *cobra.Command {
	logoCommand := &cobra.Command{
		Use:   "logo",
		Short: "Set, download or remove the logo of the custom landing page",
	}
	setCommand := newOperationCommand(operationCommand{
		use:       "set <file>",
		short:     "Use an image as the logo: PNG, WebP or SVG, 256 KiB at most",
		example:   "  ankra domains landing-page logo set logo.svg",
		arguments: cobra.ExactArgs(1),
		invoke: func(command *cobra.Command, arguments []string) (json.RawMessage, error) {
			contentType, isKnown := map[string]string{".png": "image/png", ".webp": "image/webp", ".svg": "image/svg+xml"}[strings.ToLower(filepath.Ext(arguments[0]))]
			if !isKnown {
				return nil, withExitCode(exitUsage, fmt.Errorf("%s is not a .png, .webp or .svg file", arguments[0]))
			}
			image, readError := readDocumentFile(command, arguments[0])
			if readError != nil {
				return nil, readError
			}
			if len(image) == 0 || len(image) > domainLandingLogoLimit {
				return nil, withExitCode(exitUsage, fmt.Errorf("%s is %d bytes; a logo has 1 byte to 256 KiB", arguments[0], len(image)))
			}
			document, setError := apiClient.SetDomainLandingLogo(command.Context(), contentType, image)
			return domainLandingWriteAnswer(document, setError, "storing the logo")
		},
		human: printDomainLandingSettings,
	})
	deleteCommand := newOperationCommand(operationCommand{
		use:       "delete",
		aliases:   []string{"remove", "rm"},
		short:     "Remove the logo",
		example:   "  ankra domains landing-page logo delete",
		arguments: cobra.NoArgs,
		invoke: func(command *cobra.Command, arguments []string) (json.RawMessage, error) {
			if confirmError := confirmOrganisationChange(command, "The logo comes off the landing page of every domain that shows it."); confirmError != nil {
				return nil, confirmError
			}
			document, deleteError := apiClient.DeleteDomainLandingLogo(command.Context())
			return domainLandingWriteAnswer(document, deleteError, "removing the logo")
		},
		human: printDomainLandingSettings,
	})
	deleteCommand.Flags().BoolP("yes", "y", false, "Skip the confirmation prompt")
	downloadCommand := &cobra.Command{
		Use:     "download <file>",
		Short:   "Write the logo to a new file",
		Example: "  ankra domains landing-page logo download logo.svg",
		Args:    cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			image, readError := apiClient.GetDomainLandingLogo(command.Context())
			if readError != nil {
				return fmt.Errorf("reading the logo: %w", readError)
			}
			file, createError := os.OpenFile(arguments[0], os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
			if errors.Is(createError, os.ErrExist) {
				return withExitCode(exitUsage, fmt.Errorf("%s exists already; name another file", arguments[0]))
			}
			if createError != nil {
				return fmt.Errorf("creating %s: %w", arguments[0], createError)
			}
			_, writeError := file.Write(image)
			if finishError := errors.Join(writeError, file.Close()); finishError != nil {
				return fmt.Errorf("writing %s: %w", arguments[0], finishError)
			}
			_, _ = fmt.Fprintf(command.OutOrStdout(), "Wrote the logo to %s.\n", arguments[0])
			return nil
		},
	}
	logoCommand.AddCommand(setCommand, downloadCommand, deleteCommand)
	return logoCommand
}
