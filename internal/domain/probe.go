package domain

// ProbeResult — обезличенный диагностический снимок одного ящика.
type ProbeResult struct {
	Mode         string   `json:"mode"`
	Profile      string   `json:"profile"`
	Folders      int      `json:"folders"`
	Capabilities []string `json:"capabilities"`
	UIDValidity  uint32   `json:"uidvalidity"`
	Messages     uint32   `json:"messages"`
}
