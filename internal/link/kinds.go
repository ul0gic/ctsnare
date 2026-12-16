// Does:  Lists every kind of fact a hit can carry, one registry row per kind.
// Holds: A kind is added by one constant and one row here; no other code in the package names a kind.

package link

const (
	KindKey     Kind = "key"
	KindFavicon Kind = "favicon"
	KindTitle   Kind = "title"
	KindPattern Kind = "pattern"
	KindCert    Kind = "cert"
	KindTarget  Kind = "target"
	KindTGBot   Kind = "tgbot"
	KindTGChat  Kind = "tgchat"
	KindEmail   Kind = "email"
	KindWallet  Kind = "wallet"
	KindKit     Kind = "kit"
	KindASN     Kind = "asn"
	KindNS      Kind = "ns"
)

var Kinds = []KindInfo{
	{Kind: KindKey, Label: "same key holder", Hash: true, Announce: true},
	{Kind: KindFavicon, Label: "same favicon", Hash: true, Announce: true},
	{Kind: KindTitle, Label: "same page title", Hash: false, Announce: false},
	{Kind: KindPattern, Label: "same naming pattern", Hash: false, Announce: true},
	{Kind: KindCert, Label: "same certificate", Hash: true, Announce: false},
	{Kind: KindTarget, Label: "posts to the same place", Hash: false, Announce: true},
	{Kind: KindTGBot, Label: "same Telegram bot", Hash: false, Announce: true},
	{Kind: KindTGChat, Label: "same Telegram chat", Hash: false, Announce: false},
	{Kind: KindEmail, Label: "same email address in page", Hash: false, Announce: false},
	{Kind: KindWallet, Label: "same wallet address in page", Hash: false, Announce: true},
	{Kind: KindKit, Label: "same kit rule matched", Hash: false, Announce: false},
	{Kind: KindASN, Label: "same hosting network", Hash: false, Announce: false},
	{Kind: KindNS, Label: "same nameserver", Hash: false, Announce: false},
}
