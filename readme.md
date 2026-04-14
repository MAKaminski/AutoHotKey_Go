# ☎️ Backend Toolbar 

Welcome to the ultimate desktop companion for our customer service and collections teams! This tool acts as the invisible bridge between our legacy systems (Shaw) and our modern phone systems (Genesys Cloud).

It takes the manual data entry, the guessing games around timezones, and the worry of accidentally overcalling a customer entirely out of the equation.

## 🚀 How It Works

When an agent clicks a phone button (like "Primary Cell"), the toolbar instantly springs into action behind the scenes:

1. **The Scrape:** It seamlessly locates the active Shaw window and extracts the customer account number.
2. **The Guardrails:** It validates the customer timezone against the agent location to ensure quiet hour compliance.
3. **The Do Not Call Check:** It checks the shared network drive to verify that no other agent has dialed this number in the last 60 minutes.
4. **The Handoff:** It pushes the verified phone number directly into Genesys Cloud and initiates the call.

It also provides one click access to customer images, email templates, and repo holds.

## ⚡ Why Go?

In production support environments, stability and speed are everything. We migrated this tool from legacy AutoHotKey scripts to a compiled Go application for three massive reasons:

* **Zero Overhead:** A Go binary uses almost zero memory and launches instantly.
* **No File Locking Collisions:** By shifting our frequency checks to isolated text files, we eliminated the SMB network crashing that happens when hundreds of users try to read the same file simultaneously.
* **Bulletproof Native API:** We are talking directly to the Win32 API. No browser sandboxes, no Chromium dependencies, and no bloated web frameworks. It just works.

## ⚙️ Configuration & Deployment

To deploy this to the floor, you only need three files sitting in a shared network drive directory:

1. `GenesysToolbar.exe` (The engine)
2. `GenesysToolbar.exe.manifest` (The UI painter)
3. `config.json` (The routing rules)

**Example config.json:**

```json
{
  "lookup_exe": "\\\\fifsfiles\\apps\\AutoHotKey\\AutoHotKeyShawLookup\\AutoHotKeyShawLookup.exe",
  "dialed_log_path": "\\\\fifsfiles\\apps\\AutoHotKey\\DialedNumbers",
  "block_log_path": "\\\\fifsfiles\\apps\\AutoHotKey\\BlockFromDialerForToday",
  "error_logging": {
    "folder": "logs",
    "retention_days": 30
  },
  "app_titles": {
    "shaw_gui": "Shaw Systems Associates",
    "loan_manager": "Loan Manager - Google Chrome"
  }
}
