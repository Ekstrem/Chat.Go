package queries

import "strings"

// MatchesAddressee ports Chat.Application.Queries.Search's matcher exactly.
// It accepts @role, @role@product, ALL@product, or a role-only value. Matching
// is case-insensitive; @role@product splits at the last '@'. Bare ALL is a
// role-only broadcast match and therefore does not restrict product.
func MatchesAddressee(item AddresseeView, filter string) bool {
	value := strings.TrimSpace(filter)
	separator := strings.LastIndex(value, "@")
	if strings.HasPrefix(value, "@") && separator > 0 {
		return strings.EqualFold(item.Role, value[:separator]) &&
			strings.EqualFold(item.Product, value[separator+1:])
	}
	if len(value) >= len("ALL@") && strings.EqualFold(value[:len("ALL@")], "ALL@") {
		return strings.EqualFold(item.Role, "ALL") &&
			strings.EqualFold(item.Product, value[len("ALL@"):])
	}
	return strings.EqualFold(item.Role, value)
}
