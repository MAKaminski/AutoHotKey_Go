package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/atotto/clipboard"
	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"
	"github.com/lxn/win"
)

// --- DATA STRUCTURES ---
type Config struct {
	LookupExe     string `json:"lookup_exe"`
	DialedLogPath string `json:"dialed_log_path"`
	BlockLogPath  string `json:"block_log_path"`
	ErrorLogging  struct {
		Folder        string `json:"folder"`
		RetentionDays int    `json:"retention_days"`
	} `json:"error_logging"`
	AppTitles map[string]string `json:"app_titles"`
}

// --- GLOBALS ---
var (
	conf          Config
	mainWindow    *walk.MainWindow
	statusLabel   *walk.StatusBarItem
	consoleOutput *walk.TextEdit
	isProcessing  atomic.Bool
	adUser        string
	vLocation     string = "Houston"
	vSystem       string = "Shaw Loan Manager"
	vCallCode     string = "013"
	iniFileName   string = "hotscripts.ini"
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

func ensureIniExists() {
	if _, err := os.Stat(iniFileName); os.IsNotExist(err) {
		log.Println("hotscripts.ini not found. Creating default template...")
		var builder strings.Builder
		builder.WriteString("[Custom]\r\n")
		for i := 'A'; i <= 'L'; i++ {
			builder.WriteString(fmt.Sprintf("Text%c=\r\n", i))
		}
		os.WriteFile(iniFileName, []byte(builder.String()), 0666)
	}
}

// --- BUSINESS LOGIC ---
func isSafeToCall(tzCode string, location string) (bool, string) {
	now := time.Now()
	hour := now.Hour()

	if location == "Houston" {
		hour += 1
	}
	if location == "Phoenix" {
		hour += 2
	}
	if hour >= 24 {
		hour -= 24
	}

	limits := map[string][2]int{
		"1A": {8, 19}, "2E": {8, 20}, "3C": {9, 21},
		"4M": {10, 22}, "5P": {11, 23}, "6K": {12, 1}, "7H": {13, 2},
	}

	rangeVal, ok := limits[tzCode]
	if !ok {
		return false, "I couldn't verify the timezone for this account. Please check it manually."
	}

	start, end := rangeVal[0], rangeVal[1]
	if start > end {
		if hour >= start || hour <= end {
			return true, ""
		}
	} else {
		if hour >= start && hour <= end {
			return true, ""
		}
	}

	return false, "Wait: You cannot call this timezone right now (Quiet Hours)."
}

func checkFrequencyLimits(phone string) (bool, string) {
	logPath := filepath.Join(conf.DialedLogPath, phone+".txt")
	info, err := os.Stat(logPath)

	if err == nil {
		if time.Since(info.ModTime()) < time.Hour {
			calledBy, _ := os.ReadFile(logPath)
			return false, fmt.Sprintf("Stop: Your coworker [%s] already called this number recently.", string(calledBy))
		}
	}

	clipboard.WriteAll("")
	cmd := exec.Command(".\\RecentlyCalledCheck\\RecentlyCalledCheck.exe", phone)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	cmd.Run()
	time.Sleep(200 * time.Millisecond)

	recentCheck, _ := clipboard.ReadAll()
	recentCheck = strings.TrimSpace(recentCheck)

	if recentCheck != "" && recentCheck != "N" {
		return false, fmt.Sprintf("Phone system shows this was called %s hour(s) ago.", recentCheck)
	}

	os.MkdirAll(conf.DialedLogPath, 0755)
	os.WriteFile(logPath, []byte(adUser), 0666)
	return true, ""
}

// --- CORE ENGINE ---
func processAction(actionType string, field string) {
	if isProcessing.Load() {
		return
	}
	isProcessing.Store(true)
	defer isProcessing.Store(false)

	logUI("Looking for account number...")

	acct := scrapeAccount()
	if acct == "" {
		logUI("Hmm, I couldn't find an account number. Is the Shaw window open?")
		return
	}

	switch actionType {
	case "DIAL":
		handleDial(acct, field)
	case "IMAGES":
		logUI(fmt.Sprintf("Opening images for account ending in ...%s", acct[len(acct)-4:]))
		exec.Command("rundll32", "url.dll,FileProtocolHandler", fmt.Sprintf("http://intranet/generalfifstools/ViewAccountImages.aspx?CUSLOAN=%s", acct)).Start()
	case "EMAIL":
		logUI("Drafting email...")
		email := callLookup(acct, "USER-ALPHA-30-11")
		exec.Command("rundll32", "url.dll,FileProtocolHandler", "mailto:"+email).Start()
	case "REPO_HOLD":
		logUI("Drafting Repo Hold request...")
		exec.Command("rundll32", "url.dll,FileProtocolHandler", fmt.Sprintf("mailto:Close Repo?cc=%s&subject=Hold repo for %s", adUser, acct)).Start()
	case "REMOVE_DIALER":
		os.MkdirAll(conf.BlockLogPath, 0755)
		os.WriteFile(filepath.Join(conf.BlockLogPath, acct+".txt"), []byte("1"), 0666)
		logUI("Success: Account removed from today's dialer list.")
	}
}

func handleDial(acct string, field string) {
	tz := callLookup(acct, "fic-time-zone-ind")
	safe, reason := isSafeToCall(tz, vLocation)
	if !safe {
		logUI("Call Blocked: " + reason)
		walk.MsgBox(mainWindow, "Timezone Restricted", reason, walk.MsgBoxIconWarning)
		return
	}

	phone := callLookup(acct, field)
	if phone == "" || phone == "NoValueFound" {
		logUI("There is no phone number saved in that specific field.")
		return
	}

	canCall, limitReason := checkFrequencyLimits(phone)
	if !canCall {
		logUI("Call Blocked: " + limitReason)
		walk.MsgBox(mainWindow, "Do Not Call", limitReason, walk.MsgBoxIconWarning)
		return
	}

	logUI("Safe to call. Dialing now...")
	script := fmt.Sprintf(`$ws = New-Object -ComObject WScript.Shell; if($ws.AppActivate('Genesys Cloud')){ $ws.SendKeys('{tab 19}{enter}'); Start-Sleep -m 1000; $ws.SendKeys('%s'); Start-Sleep -m 500; $ws.SendKeys('{tab}{enter}{tab}%s{enter}{enter}{enter}') }`, vCallCode, phone)
	cmd := exec.Command("powershell", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	cmd.Run()
}

func scrapeAccount() string {
	var script string
	if vSystem == "Shaw GUI" {
		script = `$ws = New-Object -ComObject WScript.Shell; if($ws.AppActivate('Shaw Systems Associates')){ Start-Sleep -m 500; $ws.SendKeys('%f{DOWN 2}{RIGHT}{DOWN}{ENTER}'); Start-Sleep -m 500; $ws.SendKeys('^c') }`
	} else {
		script = `$ws = New-Object -ComObject WScript.Shell; if($ws.AppActivate('Loan Manager - Google Chrome')){ Start-Sleep -m 500; $ws.SendKeys('^faccount #{ESC}'); Start-Sleep -m 200; for($i=0; $i -lt 19; $i++){$ws.SendKeys('+{RIGHT}')}; $ws.SendKeys('^c') }`
	}

	cmd := exec.Command("powershell", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	cmd.Run()

	time.Sleep(600 * time.Millisecond)
	acct, _ := clipboard.ReadAll()
	acct = strings.TrimSpace(acct)
	if !strings.HasPrefix(acct, "5") {
		return ""
	}
	return acct
}

func callLookup(acct string, field string) string {
	out, err := exec.Command(conf.LookupExe, acct, field).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func logUI(msg string) {
	if consoleOutput != nil {
		mainWindow.Synchronize(func() { consoleOutput.AppendText(msg + "\r\n") })
	}
}

// --- MAIN UI ---
func main() {
	adUser = os.Getenv("USERNAME")
	file, _ := os.ReadFile("config.json")
	json.Unmarshal(file, &conf)

	ensureIniExists()

	var topMostCheck *walk.CheckBox

	MainWindow{
		AssignTo: &mainWindow,
		Title:    "Support Toolbar v6.0",
		MinSize:  Size{Width: 620, Height: 600}, // Slightly wider to accommodate friendly labels
		Layout:   VBox{MarginsZero: false},
		Children: []Widget{
			// CARD 1: Setup
			GroupBox{
				Title:  "My Setup",
				Layout: Grid{Columns: 4},
				Children: []Widget{
					Label{Text: "Office Location:"},
					ComboBox{
						Value: vLocation,
						Model: []string{"Atlanta", "Houston", "Phoenix"},
					},
					Label{Text: "System in use:"},
					ComboBox{
						Value: vSystem,
						Model: []string{"Shaw Loan Manager", "Shaw GUI"},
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

			// CARD 2: Dialing
			GroupBox{
				Title:  "Make a Call",
				Layout: VBox{},
				Children: []Widget{
					// Rearranged into a clean 3x3 grid for the longer, friendly names
					Composite{
						Layout: Grid{Columns: 3, MarginsZero: true},
						Children: []Widget{
							PushButton{Text: "Primary Cell", OnClicked: func() { processAction("DIAL", "FIC-OL-ALPHANUM03") }},
							PushButton{Text: "Home Phone", OnClicked: func() { processAction("DIAL", "fic-hphone") }},
							PushButton{Text: "Work Phone", OnClicked: func() { processAction("DIAL", "FIC-BPHONE") }},

							PushButton{Text: "Other Phone", OnClicked: func() { processAction("DIAL", "FIC-OTHER-PHONE") }},
							PushButton{Text: "Secondary Cell", OnClicked: func() { processAction("DIAL", "md1-cell-phone") }},
							PushButton{Text: "Alt Home", OnClicked: func() { processAction("DIAL", "alternateaddresshomephone") }},

							PushButton{Text: "Alt Other", OnClicked: func() { processAction("DIAL", "alternateaddressotherphone") }},
							PushButton{Text: "Related Home", OnClicked: func() { processAction("DIAL", "MD5-RELATED-PARTY-HOME-PH") }},
							PushButton{Text: "Related Other", OnClicked: func() { processAction("DIAL", "MD5-RELATED-PARTY-OTH-PH") }},
						},
					},
				},
			},

			// CARD 3: Utilities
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

			// CARD 4: History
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
	}.Run()
}
