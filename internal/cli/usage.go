package cli

// Version is set at build time with -ldflags "-X github.com/DocStyleOrg/bdown/internal/cli.Version=..."
var Version = "dev"

var subUsage = map[string]string{
	"emails": `bdown emails <subcommand>

  list                      List emails (newest first)
  get ID                    Show an email, rendered on a terminal (--raw, --body)
  preview FILE.md|-         Render a local draft without sending it anywhere
  create [FILE.md]          Create a draft (or schedule with --schedule)
  update ID [FILE.md]       Change subject, body, description or slug
  edit ID                   Edit an email in $VISUAL/$EDITOR, then confirm and save
  test ID --to ADDR         Send a test copy of a draft to specific addresses
  publish ID [--at TIME]    Send to subscribers now or at TIME
  stats ID                  Show analytics for a sent email
  delete ID                 Delete an email

FILE.md may start with front matter:
  ---
  subject: My subject
  description: Preview text
  slug: my-subject
  ---
`,
	"subs": `bdown subs <subcommand>

  list                      List subscribers
  count                     Count subscribers matching filters
  get ID|EMAIL              Show a subscriber
  add EMAIL... | -          Add subscribers ("-" reads one address per line from stdin)
  update ID|EMAIL           Change notes, address or tags
  unsubscribe ID|EMAIL      Mark a subscriber as unsubscribed
  delete ID|EMAIL           Permanently delete a subscriber
`,
	"tags": `bdown tags <subcommand>

  list                      List tags
  create NAME               Create a tag
  delete ID|NAME            Delete a tag
`,
}
