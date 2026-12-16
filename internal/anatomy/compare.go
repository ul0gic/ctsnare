// Does:  Compares the browser identity's read of a site with the tool's read and names the features that differ.
// Holds: A rate-limited or failing answer on either side gives the empty verdict, and reasons keep the order status, redirect, title, form.

package anatomy

import "strings"

// Why: 429 Too Many Requests is a limit on the client, not a different page (RFC 6585 section 4).
const tooManyRequests = 429

type Verdict string

func Compare(browser, tool Summary) Verdict {
	if unanswered(browser.Status) || unanswered(tool.Status) {
		return ""
	}
	var reasons []string
	if success(browser.Status) != success(tool.Status) {
		reasons = append(reasons, "status")
	}
	if browser.FinalBaseDomain != tool.FinalBaseDomain {
		reasons = append(reasons, "redirect")
	}
	if browser.Title != tool.Title {
		reasons = append(reasons, "title")
	}
	if (browser.PasswordFields > 0) != (tool.PasswordFields > 0) {
		reasons = append(reasons, "form")
	}
	if len(reasons) == 0 {
		return "same"
	}
	return Verdict(strings.Join(reasons, ","))
}

func unanswered(status int) bool {
	return status == tooManyRequests || (status >= 500 && status <= 599)
}

func success(status int) bool {
	return status >= 200 && status <= 299
}
