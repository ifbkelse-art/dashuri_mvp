package accounts

import "testing"

func TestStatusFromReportsSuspensionAndBan(t *testing.T) {
	cases := []struct {
		status string
		age    bool
		want   string
	}{
		{"active", true, ""},
		{"restricted", true, "restricted"},
		{"suspended", true, "suspended"},
		{"banned", true, "banned"},
	}
	for _, c := range cases {
		st := statusFrom(AccountRow{UserID: "u1", Status: c.status, AgeEligible: c.age})
		got := ""
		if st.Restriction != nil {
			got = *st.Restriction
		}
		if got != c.want {
			t.Errorf("status %q: restriction %q, want %q", c.status, got, c.want)
		}
	}
}
