package queries

import "testing"

func TestMatchesAddresseeUsesCurrentDotNetFormsAndCaseFolding(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		item   AddresseeView
		filter string
		want   bool
	}{
		{name: "role", item: AddresseeView{Product: "Chat", Role: "@DO"}, filter: "@do", want: true},
		{name: "role needs same case-insensitive value", item: AddresseeView{Product: "Chat", Role: "@DO"}, filter: "@TE", want: false},
		{name: "role and product", item: AddresseeView{Product: "Chat", Role: "@DO"}, filter: "  @do@cHaT  ", want: true},
		{name: "role and wrong product", item: AddresseeView{Product: "XDiary", Role: "@DO"}, filter: "@DO@Chat", want: false},
		{name: "broadcast and product", item: AddresseeView{Product: "Chat", Role: "ALL"}, filter: "all@cHaT", want: true},
		{name: "broadcast wrong product", item: AddresseeView{Product: "XDiary", Role: "ALL"}, filter: "ALL@Chat", want: false},
		{name: "bare broadcast is role-only across products", item: AddresseeView{Product: "XDiary", Role: "ALL"}, filter: "all", want: true},
		{name: "ordinary role without prefix does not gain product semantics", item: AddresseeView{Product: "Chat", Role: "DO"}, filter: "DO@Chat", want: false},
		{name: "at-prefixed ALL is an ordinary role", item: AddresseeView{Product: "Chat", Role: "ALL"}, filter: "@ALL@Chat", want: false},
		{name: "last separator matches dot net behavior", item: AddresseeView{Product: "extra", Role: "@DO@Chat"}, filter: "@DO@Chat@extra", want: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			if got := MatchesAddressee(test.item, test.filter); got != test.want {
				t.Fatalf("MatchesAddressee(%#v, %q) = %v, want %v", test.item, test.filter, got, test.want)
			}
		})
	}
}
