# Support Toolbar

A lightweight Windows desktop companion for customer service and collections teams. This tool bridges your CRM system and a click-to-dial phone platform, automating account lookup, timezone compliance checks, call-frequency limits, and call initiation in a single click.

## How It Works

When an agent clicks a phone button, the toolbar:

1. **Scrapes** the active CRM window for the customer account number
2. **Validates** the customer's timezone against configurable quiet-hour rules
3. **Checks** a shared log to ensure no coworker has dialed the same number in the last 60 minutes
4. **Dials** by pushing the verified number into the configured phone platform

It also provides one-click access to customer images, email templates, and workflow actions (repo hold, dialer removal).

## Why Go?

- **Zero overhead**: the compiled binary uses minimal memory and launches instantly
- **No file-lock collisions**: per-number log files on a shared drive replace single-file frequency checks that cause SMB contention with hundreds of concurrent users
- **Direct Win32 API**: no browser sandboxes or web frameworks — just a native Windows UI

## Build

Requires Go 1.22+ on a Windows target:

```
go build -o GenesysToolbar.exe .
```

Cross-compile from Linux or macOS:

```
GOOS=windows GOARCH=amd64 go build -o GenesysToolbar.exe .
```

## Deployment

Place these three files in a directory accessible to all agents (local or shared network drive):

1. `GenesysToolbar.exe`
2. `GenesysToolbar.exe.manifest`
3. `config.json`

## Configuration

Copy `config.json.template` to `config.json` and fill in your values. The template file is annotated with a `_comment` field for guidance.

| Field | Required | Description |
|-------|----------|-------------|
| `lookup_exe` | Yes | Path to your CRM field-lookup executable (see [Lookup Interface](#lookup-interface)) |
| `recent_called_check_exe` | No | Path to a phone-system recency checker. Leave empty to skip. |
| `dialed_log_path` | Yes | Shared directory for per-number call logs (one `.txt` file per phone number) |
| `block_log_path` | No | Shared directory for accounts blocked from today's dialer |
| `error_logging.folder` | No | Directory for daily `.log` files |
| `error_logging.retention_days` | No | Days to retain log files before pruning |
| `locations[]` | Yes | Agent office locations and their hour offsets from the server's system clock |
| `default_location` | No | Location to pre-select at startup |
| `systems[]` | Yes | CRM systems with window title and scrape mode (`"web"` or `"gui"`) |
| `default_system` | No | System to pre-select at startup |
| `call_code` | No | Dial-plan prefix sent to the phone platform before the number |
| `dialer_app_title` | No | Exact window title of the phone platform application |
| `account_prefix` | No | If set, only clipboard values starting with this string are accepted as accounts |
| `image_url` | No | URL template for customer images; `%s` is replaced with the account number |
| `repo_hold_email` | No | Email address for repo hold requests |
| `timezone_field` | Yes* | CRM field key that holds the customer's timezone code (`*` if using DIAL) |
| `timezone_call_windows` | Yes* | Map of CRM timezone codes to `{start, end}` calling windows (24h integers) |
| `fields` | Yes* | Map of logical button names to your CRM's actual lookup field keys (`*` if using DIAL) |

### Office Locations and Hour Offsets

`hour_offset` is added to the server's local clock hour when computing whether it is within a customer's calling window. Set it to the signed difference between the server timezone and your agents' local timezone. Example: server runs Eastern time, Central office → `hour_offset: -1`.

### Timezone Call Windows

Keys are whatever timezone codes your CRM returns for customers. Values are `{start, end}` in 24-hour format. For overnight windows (e.g., 10 PM–2 AM) set `start > end`.

### Phone Button Fields

The `fields` map connects each dial button to a CRM lookup key:

```json
"fields": {
  "primary_cell":   "your-crm-cell-field-key",
  "home_phone":     "your-crm-home-field-key",
  ...
}
```

Buttons are only rendered for keys present in this map — remove a key to hide its button.

## Lookup Interface

`lookup_exe` is called as a subprocess:

```
lookup.exe <account_number> <field_key>
```

It should print the field value to **stdout** and exit 0. If the field is not found, print nothing or the string `NoValueFound`. You are responsible for implementing this executable for your CRM system.

### Optional: Phone System Recency Checker

`recent_called_check_exe` is called with the phone number as the only argument. It should write one of the following to the **clipboard** (not stdout) before exiting:

- Empty string or `N` → no recent call, proceed
- A number (e.g. `2`) → called this many hours ago, block the call

## Scrape Modes

| Mode | Behaviour |
|------|-----------|
| `web` | Uses browser find (`Ctrl+F`) to locate the account number field, then copies it |
| `gui` | Uses the application's File menu to navigate to and copy the account number |

Adapt the PowerShell scripts in `scrapeAccount()` inside `main.go` if your CRM requires different keystrokes.

## Extending

- **Add phone buttons**: add an entry to the `phoneButtons` slice in `main.go` and the corresponding key to `fields` in `config.json`
- **Add locations**: add entries to `locations[]` in config
- **Add timezone rules**: add entries to `timezone_call_windows` in config using your CRM's timezone codes
- **Add CRM systems**: add entries to `systems[]` in config; add a new `scrape_mode` branch in `scrapeAccount()` if the scraping logic differs from `web` or `gui`

## License

MIT — see [LICENSE](LICENSE).
