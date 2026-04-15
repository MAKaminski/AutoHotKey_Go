package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/atotto/clipboard"
	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"
	"github.com/lxn/win"
)

// --- DATA STRUCTURES ---

// OfficeLocation maps an agent office name to an hour offset from the server's
// local clock. Use positive values for timezones ahead of the server, negative
// for timezones behind. For example, if the server runs Eastern time and you
// have a Central office, set hour_offset to -1.
type OfficeLocation struct {
	Name       string `json:"name"`
	HourOffset int    `json:"hour_offset"`
}

// TZCallWindow defines the legal calling window for a customer timezone code.
// Start and End are 24-hour integers (0–23). Set Start > End for overnight
// windows (e.g. Start:22, End:2 means 10 PM–2 AM).
type TZCallWindow struct {
	Start int `json:"start"`
	End   int `json:"end"`
}

// SystemConfig describes a CRM system the toolbar can scrape account numbers
// from. ScrapeMode must be "web" (browser-based CRM) or "gui" (native app).
type SystemConfig struct {
	Name        string `json:"name"`
	ScrapeMode  string `json:"scrape_mode"`  // "web" or "gui"
	WindowTitle string `json:"window_title"` // exact title to AppActivate
}

// Config is the full application configuration loaded from config.json.
type Config struct {
	LookupExe            string `json:"lookup_exe"`
	RecentCalledCheckExe string `json:"recent_called_check_exe"`
	DialedLogPath        string `json:"dialed_log_path"`
	BlockLogPath         string `json:"block_log_path"`
	ErrorLogging         struct {
		Folder        string `json:"folder"`
		RetentionDays int    `json:"retention_days"`
	} `json:"error_logging"`
	Locations       []OfficeLocation        `json:"locations"`
	DefaultLocation string                  `json:"default_location"`
	Systems         []SystemConfig          `json:"systems"`
	DefaultSystem   string                  `json:"default_system"`
	CallCode        string                  `json:"call_code"`
	DialerAppTitle  string                  `json:"dialer_app_title"`
	AccountPrefix   string                  `json:"account_prefix"`
	ImageURL        string                  `json:"image_url"`
	RepoHoldEmail   string                  `json:"repo_hold_email"`
	TimezoneField   string                  `json:"timezone_field"`
	TZCallWindows   map[string]TZCallWindow `json:"timezone_call_windows"`
	Fields          map[string]string       `json:"fields"`
}

// --- GLOBALS ---

var (
	conf          Config
	mainWindow    *walk.MainWindow
	consoleOutput *walk.TextEdit
	isProcessing  atomic.Bool
	adUser        string
	vLocation     string
	vSystem       string
	reNonDigit    = regexp.MustCompile(`[^0-9]`)
	dialedLogMu   sync.Mutex
)

// --- HELPERS ---

func setAlwaysOnTop(form walk.Form, onTop bool) {
	if form == nil {
		return
	}
	hWnd := form.Handle()
	if onTop {
		win.SetWindowPos(hWnd, win.HWND_TOPMOST, 0, 0, 0, 0, win.SWP_NOMOVE|win.SWP_NOSIZE)
	} else {
		win.SetWindowPos(hWnd, win.HWND_NOTOPMOST, 0, 0, 0, 0, win.SWP_NOMOVE|win.SWP_NOSIZE)
	}
}

// fatalDialog shows a native Win32 message box without requiring walk
// initialization. Safe to call before the main window is created.
func fatalDialog(title, msg string) {
	t, _ := syscall.UTF16PtrFromString(title)
	m, _ := syscall.UTF16PtrFromString(msg)
	win.MessageBox(0, m, t, 0x10) // 0x10 = MB_ICONERROR | MB_OK
}

// sanitizePhone strips all non-digit characters. Use this on any phone number
// before passing it to a PowerShell script to prevent command injection.
func sanitizePhone(s string) string {
	return reNonDigit.ReplaceAllString(s, "")
}

func logDisk(msg string) {
	if conf.ErrorLogging.Folder == "" {
		return
	}
	if err := os.MkdirAll(conf.ErrorLogging.Folder, 0755); err != nil {
		return
	}
	fname := filepath.Join(conf.ErrorLogging.Folder, time.Now().Format("2006-01-02")+".log")
	f, err := os.OpenFile(fname, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "[%s] %s\n", time.Now().Format("15:04:05"), msg)
}

func pruneLogs() {
	if conf.ErrorLogging.Folder == "" || conf.ErrorLogging.RetentionDays <= 0 {
		return
	}
	cutoff := time.Now().AddDate(0, 0, -conf.ErrorLogging.RetentionDays)
	entries, err := os.ReadDir(conf.ErrorLogging.Folder)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".log") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		if info.ModTime().Before(cutoff) {
			os.Remove(filepath.Join(conf.ErrorLogging.Folder, e.Name()))
		}
	}
}

func logUI(msg string) {
	log.Println(msg)
	logDisk(msg)
	if consoleOutput != nil && mainWindow != nil {
		mainWindow.Synchronize(func() { consoleOutput.AppendText(msg + "\r\n") })
	}
}

// --- BUSINESS LOGIC ---

func isSafeToCall(tzCode string) (bool, string) {
	now := time.Now()
	hour := now.Hour()

	for _, loc := range conf.Locations {
		if loc.Name == vLocation {
			hour += loc.HourOffset
			break
		}
	}
	hour = ((hour % 24) + 24) % 24 // normalize to 0–23

	window, ok := conf.TZCallWindows[tzCode]
	if !ok {
		return false, fmt.Sprintf("Cannot verify timezone code %q — please check manually.", tzCode)
	}

	start, end := window.Start, window.End
	var allowed bool
	if start > end { // overnight window wraps past midnight
		allowed = hour >= start || hour <= end
	} else {
		allowed = hour >= start && hour <= end
	}

	if !allowed {
		return false, "Wait: You cannot call this timezone right now (Quiet Hours)."
	}
	return true, ""
}

func checkFrequencyLimits(phone string) (bool, string) {
	// In-process mutex prevents two rapid clicks from both passing the check
	// before either writes the log file. Cross-process safety relies on the
	// per-number file scheme on the shared drive.
	dialedLogMu.Lock()
	defer dialedLogMu.Unlock()

	logPath := filepath.Join(conf.DialedLogPath, phone+".txt")
	info, err := os.Stat(logPath)
	if err == nil && time.Since(info.ModTime()) < time.Hour {
		calledBy, _ := os.ReadFile(logPath)
		return false, fmt.Sprintf("Stop: A coworker [%s] already called this number recently.",
			strings.TrimSpace(string(calledBy)))
	}

	// Optional: check phone system via an external EXE that communicates its
	// result through the clipboard.
	if conf.RecentCalledCheckExe != "" {
		if err := clipboard.WriteAll(""); err == nil {
			cmd := exec.Command(conf.RecentCalledCheckExe, phone)
			cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
			if err := cmd.Run(); err != nil {
				logUI("Warning: recent-call-check failed: " + err.Error())
			} else {
				time.Sleep(200 * time.Millisecond)
				if recentCheck, err := clipboard.ReadAll(); err == nil {
					recentCheck = strings.TrimSpace(recentCheck)
					if recentCheck != "" && recentCheck != "N" {
						return false, fmt.Sprintf("Phone system shows this was called %s hour(s) ago.", recentCheck)
					}
				}
			}
		}
	}

	if err := os.MkdirAll(conf.DialedLogPath, 0755); err != nil {
		logUI("Warning: could not create dialed log directory: " + err.Error())
		return true, ""
	}
	if err := os.WriteFile(logPath, []byte(adUser), 0644); err != nil {
		logUI("Warning: could not write dialed log: " + err.Error())
	}
	return true, ""
}

// --- CORE ENGINE ---

func processAction(actionType string, fieldKey string) {
	if isProcessing.Load() {
		return
	}
	isProcessing.Store(true)
	defer isProcessing.Store(false)

	logUI("Looking for account number...")

	acct := scrapeAccount()
	if acct == "" {
		logUI("Could not find an account number. Is the CRM window open?")
		return
	}

	switch actionType {
	case "DIAL":
		handleDial(acct, fieldKey)

	case "IMAGES":
		if conf.ImageURL == "" {
			logUI("image_url is not configured.")
			return
		}
		suffix := acct
		if len(suffix) > 4 {
			suffix = suffix[len(suffix)-4:]
		}
		logUI(fmt.Sprintf("Opening images for account ending in ...%s", suffix))
		if err := exec.Command("rundll32", "url.dll,FileProtocolHandler",
			fmt.Sprintf(conf.ImageURL, acct)).Start(); err != nil {
			logUI("Warning: could not open image URL: " + err.Error())
		}

	case "EMAIL":
		emailField, ok := conf.Fields["email"]
		if !ok {
			logUI("No 'email' field configured in fields map.")
			return
		}
		logUI("Looking up email address...")
		email := callLookup(acct, emailField)
		if err := exec.Command("rundll32", "url.dll,FileProtocolHandler",
			"mailto:"+email).Start(); err != nil {
			logUI("Warning: could not open email client: " + err.Error())
		}

	case "REPO_HOLD":
		if conf.RepoHoldEmail == "" {
			logUI("repo_hold_email is not configured.")
			return
		}
		logUI("Drafting Repo Hold request...")
		mailto := fmt.Sprintf("mailto:%s?cc=%s&subject=Hold repo for %s",
			conf.RepoHoldEmail, adUser, acct)
		if err := exec.Command("rundll32", "url.dll,FileProtocolHandler",
			mailto).Start(); err != nil {
			logUI("Warning: could not open email client: " + err.Error())
		}

	case "REMOVE_DIALER":
		if conf.BlockLogPath == "" {
			logUI("block_log_path is not configured.")
			return
		}
		if err := os.MkdirAll(conf.BlockLogPath, 0755); err != nil {
			logUI("Error: could not create block log directory: " + err.Error())
			return
		}
		if err := os.WriteFile(filepath.Join(conf.BlockLogPath, acct+".txt"),
			[]byte("1"), 0644); err != nil {
			logUI("Error: could not write block log: " + err.Error())
			return
		}
		logUI("Account removed from today's dialer list.")
	}
}

func handleDial(acct string, fieldKey string) {
	if conf.TimezoneField == "" {
		logUI("timezone_field is not configured.")
		return
	}
	tzCode := callLookup(acct, conf.TimezoneField)
	safe, reason := isSafeToCall(tzCode)
	if !safe {
		logUI("Call Blocked: " + reason)
		walk.MsgBox(mainWindow, "Timezone Restricted", reason, walk.MsgBoxIconWarning)
		return
	}

	lookupField, ok := conf.Fields[fieldKey]
	if !ok {
		logUI("Configuration error: unknown field key " + fieldKey)
		return
	}
	phone := callLookup(acct, lookupField)
	if phone == "" || phone == "NoValueFound" {
		logUI("There is no phone number saved in that field.")
		return
	}

	phone = sanitizePhone(phone)
	if len(phone) < 7 {
		logUI("Invalid phone number returned from lookup.")
		return
	}

	canCall, limitReason := checkFrequencyLimits(phone)
	if !canCall {
		logUI("Call Blocked: " + limitReason)
		walk.MsgBox(mainWindow, "Do Not Call", limitReason, walk.MsgBoxIconWarning)
		return
	}

	dialerTitle := conf.DialerAppTitle
	if dialerTitle == "" {
		dialerTitle = "Dialer"
	}
	dialerTitle = strings.ReplaceAll(dialerTitle, "'", "''") // escape single quotes
	callCode := sanitizePhone(conf.CallCode)

	logUI("Safe to call. Dialing now...")
	// phone is digits-only from sanitizePhone; safe to interpolate.
	script := fmt.Sprintf(
		`$ws = New-Object -ComObject WScript.Shell; if($ws.AppActivate('%s')){ $ws.SendKeys('{tab 19}{enter}'); Start-Sleep -m 1000; $ws.SendKeys('%s'); Start-Sleep -m 500; $ws.SendKeys('{tab}{enter}{tab}%s{enter}{enter}{enter}') }`,
		dialerTitle, callCode, phone,
	)
	cmd := exec.Command("powershell", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := cmd.Run(); err != nil {
		logUI("Warning: dial script failed: " + err.Error())
	}
}

func scrapeAccount() string {
	var sysConf *SystemConfig
	for i := range conf.Systems {
		if conf.Systems[i].Name == vSystem {
			sysConf = &conf.Systems[i]
			break
		}
	}
	if sysConf == nil {
		logUI("No system config found for: " + vSystem)
		return ""
	}

	title := strings.ReplaceAll(sysConf.WindowTitle, "'", "''") // escape for PS

	var script string
	if sysConf.ScrapeMode == "gui" {
		// GUI mode: open File menu and copy account from the desktop app.
		// %%f produces a literal %f (Alt+F) in the final PowerShell string.
		script = fmt.Sprintf(
			`$ws = New-Object -ComObject WScript.Shell; if($ws.AppActivate('%s')){ Start-Sleep -m 500; $ws.SendKeys('%%f{DOWN 2}{RIGHT}{DOWN}{ENTER}'); Start-Sleep -m 500; $ws.SendKeys('^c') }`,
			title)
	} else {
		// Web mode: use Ctrl+F to locate the account field in a browser CRM.
		script = fmt.Sprintf(
			`$ws = New-Object -ComObject WScript.Shell; if($ws.AppActivate('%s')){ Start-Sleep -m 500; $ws.SendKeys('^faccount #{ESC}'); Start-Sleep -m 200; for($i=0; $i -lt 19; $i++){$ws.SendKeys('+{RIGHT}')}; $ws.SendKeys('^c') }`,
			title)
	}

	cmd := exec.Command("powershell", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := cmd.Run(); err != nil {
		logUI("Warning: scrape script failed: " + err.Error())
		return ""
	}

	time.Sleep(600 * time.Millisecond)
	acct, err := clipboard.ReadAll()
	if err != nil {
		logUI("Warning: could not read clipboard: " + err.Error())
		return ""
	}
	acct = strings.TrimSpace(acct)
	if conf.AccountPrefix != "" && !strings.HasPrefix(acct, conf.AccountPrefix) {
		return ""
	}
	return acct
}

func callLookup(acct string, field string) string {
	if conf.LookupExe == "" {
		return ""
	}
	out, err := exec.Command(conf.LookupExe, acct, field).Output()
	if err != nil {
		logUI(fmt.Sprintf("Warning: lookup failed for field %q: %v", field, err))
		return ""
	}
	return strings.TrimSpace(string(out))
}

// --- VALIDATION ---

func validateConfig() error {
	if conf.LookupExe == "" {
		return fmt.Errorf("lookup_exe is required")
	}
	if conf.DialedLogPath == "" {
		return fmt.Errorf("dialed_log_path is required")
	}
	if len(conf.Systems) == 0 {
		return fmt.Errorf("at least one system must be defined in systems[]")
	}
	if len(conf.Locations) == 0 {
		return fmt.Errorf("at least one location must be defined in locations[]")
	}
	return nil
}

// --- MAIN UI ---

func main() {
	adUser = os.Getenv("USERNAME")

	// Load config.json with clear error dialogs on failure.
	// fatalDialog uses win.MessageBox directly — safe before walk is initialized.
	data, err := os.ReadFile("config.json")
	if err != nil {
		fatalDialog("Startup Error",
			"config.json not found.\n\nCopy config.json.template to config.json and fill in your settings.")
		return
	}
	if err := json.Unmarshal(data, &conf); err != nil {
		fatalDialog("Startup Error", "config.json is not valid JSON:\n\n"+err.Error())
		return
	}
	if err := validateConfig(); err != nil {
		fatalDialog("Startup Error", "config.json is missing required fields:\n\n"+err.Error())
		return
	}

	vLocation = conf.DefaultLocation
	vSystem = conf.DefaultSystem

	go pruneLogs()

	locationNames := make([]string, len(conf.Locations))
	for i, l := range conf.Locations {
		locationNames[i] = l.Name
	}
	systemNames := make([]string, len(conf.Systems))
	for i, s := range conf.Systems {
		systemNames[i] = s.Name
	}

	// Build dial buttons dynamically — only show buttons for field keys that
	// are actually configured in the fields map.
	phoneButtons := []struct{ Label, FieldKey string }{
		{"Primary Cell", "primary_cell"},
		{"Home Phone", "home_phone"},
		{"Work Phone", "work_phone"},
		{"Other Phone", "other_phone"},
		{"Secondary Cell", "secondary_cell"},
		{"Alt Home", "alt_home"},
		{"Alt Other", "alt_other"},
		{"Related Home", "related_home"},
		{"Related Other", "related_other"},
	}
	dialWidgets := make([]Widget, 0, len(phoneButtons))
	for _, btn := range phoneButtons {
		if _, ok := conf.Fields[btn.FieldKey]; ok {
			fk := btn.FieldKey
			dialWidgets = append(dialWidgets, PushButton{
				Text:      btn.Label,
				OnClicked: func() { processAction("DIAL", fk) },
			})
		}
	}

	// Apply always-on-top shortly after the window is created.
	// mainWindow is assigned by lxn/walk during Run() initialization; we wait
	// a moment then invoke setAlwaysOnTop on the UI thread via Synchronize.
	go func() {
		time.Sleep(200 * time.Millisecond)
		if mw := mainWindow; mw != nil {
			mw.Synchronize(func() { setAlwaysOnTop(mw, true) })
		}
	}()

	var topMostCheck *walk.CheckBox
	var locationCombo, systemCombo *walk.ComboBox

	if err := (MainWindow{
		AssignTo: &mainWindow,
		Title:    "Support Toolbar v7.0",
		MinSize:  Size{Width: 620, Height: 600},
		Layout:   VBox{MarginsZero: false},
		Children: []Widget{

			GroupBox{
				Title:  "My Setup",
				Layout: Grid{Columns: 4},
				Children: []Widget{
					Label{Text: "Office Location:"},
					ComboBox{
						AssignTo: &locationCombo,
						Value:    vLocation,
						Model:    locationNames,
						OnCurrentIndexChanged: func() {
							if locationCombo != nil {
								vLocation = locationCombo.Text()
							}
						},
					},
					Label{Text: "System in use:"},
					ComboBox{
						AssignTo: &systemCombo,
						Value:    vSystem,
						Model:    systemNames,
						OnCurrentIndexChanged: func() {
							if systemCombo != nil {
								vSystem = systemCombo.Text()
							}
						},
					},
					VSpacer{ColumnSpan: 4, Size: 5},
					CheckBox{
						AssignTo:   &topMostCheck,
						ColumnSpan: 4,
						Text:       "Keep this window on top of other apps",
						Checked:    true,
						OnClicked:  func() { setAlwaysOnTop(mainWindow, topMostCheck.Checked()) },
					},
				},
			},

			GroupBox{
				Title:  "Make a Call",
				Layout: VBox{},
				Children: []Widget{
					Composite{
						Layout:   Grid{Columns: 3, MarginsZero: true},
						Children: dialWidgets,
					},
				},
			},

			GroupBox{
				Title:  "Quick Tools",
				Layout: Grid{Columns: 4},
				Children: []Widget{
					PushButton{Text: "View Images", OnClicked: func() { processAction("IMAGES", "") }},
					PushButton{Text: "Send Email", OnClicked: func() { processAction("EMAIL", "") }},
					PushButton{Text: "Hold Repo", OnClicked: func() { processAction("REPO_HOLD", "") }},
					PushButton{Text: "Do Not Call Today", OnClicked: func() { processAction("REMOVE_DIALER", "") }},
				},
			},

			GroupBox{
				Title:  "Action History",
				Layout: VBox{},
				Children: []Widget{
					TextEdit{
						AssignTo: &consoleOutput,
						ReadOnly: true,
						VScroll:  true,
					},
				},
			},
		},
	}).Run(); err != nil {
		log.Fatal("Window error: ", err)
	}
}
