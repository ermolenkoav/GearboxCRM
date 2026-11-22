package domain

import (
	"strings"
	"time"
)

type Client struct {
	ID        int64
	FirstName string
	LastName  string
	Phone     string
	Team      string
	Info      string
	CreatedAt time.Time
}

func (c Client) FullName() string { return strings.TrimSpace(c.FirstName + " " + c.LastName) }

func (c *Client) Normalize() {
	c.FirstName = strings.TrimSpace(c.FirstName)
	c.LastName = strings.TrimSpace(c.LastName)
	c.Team = strings.TrimSpace(c.Team)
	c.Info = strings.TrimSpace(c.Info)
	if p, ok := NormalizePhone(c.Phone); ok {
		c.Phone = p
	}
}

func (c Client) Validate() error {
	fe := FieldErrors{}
	if c.FirstName == "" {
		fe.Add("first_name", "err.required")
	}
	if _, ok := NormalizePhone(c.Phone); !ok {
		fe.Add("phone", "err.phone")
	}
	return fe.Err()
}

// NormalizePhone converts a phone to E.164. Russian numbers written as 8XXXXXXXXXX
// or XXXXXXXXXX (10 digits) get +7.
func NormalizePhone(s string) (string, bool) {
	var d strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			d.WriteRune(r)
		}
	}
	digits := d.String()
	plus := strings.HasPrefix(strings.TrimSpace(s), "+")
	switch {
	case !plus && len(digits) == 11 && digits[0] == '8':
		digits = "7" + digits[1:]
	case !plus && len(digits) == 10:
		digits = "7" + digits
	}
	if len(digits) < 10 || len(digits) > 15 {
		return "", false
	}
	return "+" + digits, true
}

type Device struct {
	ID         int64
	ClientID   int64
	ClientName string
	ModelID    int64
	Model      DeviceModel
	Serial     string
	Label      string
	Notes      string
	CreatedAt  time.Time
}

func (d Device) Title() string {
	t := d.Model.Title()
	if d.Label != "" {
		t += " · " + d.Label
	}
	return t
}

func (d *Device) Normalize() {
	d.Serial = strings.TrimSpace(d.Serial)
	d.Label = strings.TrimSpace(d.Label)
	d.Notes = strings.TrimSpace(d.Notes)
}

func (d Device) Validate() error {
	fe := FieldErrors{}
	if d.ModelID == 0 {
		fe.Add("model_id", "err.required")
	}
	if d.ClientID == 0 {
		fe.Add("client_id", "err.required")
	}
	return fe.Err()
}
