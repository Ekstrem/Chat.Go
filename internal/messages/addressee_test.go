package messages_test

import (
	"reflect"
	"testing"

	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/result"
	"github.com/google/uuid"

	"github.com/Ekstrem/Chat.Go/internal/messages"
)

func TestSendMessage_WhenAddresseeFormsUsed_ShouldPreserveRecipientRouting(t *testing.T) {
	for _, test := range []struct {
		name          string
		senderProduct string
		to            string
		want          []messages.AddresseeItem
	}{
		{
			name:          "short role uses sender product",
			senderProduct: "XDiary",
			to:            "@DO",
			want:          []messages.AddresseeItem{{Product: "XDiary", Role: "@DO"}},
		},
		{
			name:          "full role uses recipient product",
			senderProduct: "XDiary",
			to:            "@LM@Chat",
			want:          []messages.AddresseeItem{{Product: "Chat", Role: "@LM"}},
		},
		{
			name:          "multiple recipients cross products preserve order",
			senderProduct: "XDiary",
			to:            " @DO@Chat + @TE@XDiary + @LM ",
			want: []messages.AddresseeItem{
				{Product: "Chat", Role: "@DO"},
				{Product: "XDiary", Role: "@TE"},
				{Product: "XDiary", Role: "@LM"},
			},
		},
		{
			name:          "duplicates collapse case insensitively and first spelling wins",
			senderProduct: "XDiary",
			to:            "@DO@Chat + @do@chat + @TE@XDiary + @DO@Chat",
			want: []messages.AddresseeItem{
				{Product: "Chat", Role: "@DO"},
				{Product: "XDiary", Role: "@TE"},
			},
		},
		{
			name:          "ALL uses sender product",
			senderProduct: "XDiary",
			to:            "ALL",
			want:          []messages.AddresseeItem{{Product: "XDiary", Role: "ALL"}},
		},
		{
			name:          "ALL at product is valid and normalized",
			senderProduct: "XDiary",
			to:            "all@Chat",
			want:          []messages.AddresseeItem{{Product: "Chat", Role: "ALL"}},
		},
		{
			name:          "ALL and concrete roles for different products coexist",
			senderProduct: "XDiary",
			to:            "ALL@Chat + @TE@XDiary",
			want: []messages.AddresseeItem{
				{Product: "Chat", Role: "ALL"},
				{Product: "XDiary", Role: "@TE"},
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			operation := sendMessage(t, messages.NewDefaultAnemicModel(uuid.New()), messages.CommandSendMessage, 100, test.senderProduct, "@BE", test.to, "text")
			requireStatus(t, operation, result.Success)
			model := modelFrom(t, operation)
			if !reflect.DeepEqual(model.Addressee().Items, test.want) {
				t.Fatalf("Addressee().Items = %#v, want %#v", model.Addressee().Items, test.want)
			}
			if model.Root().Product != test.senderProduct {
				t.Fatalf("Root().Product = %q, want sender product %q", model.Root().Product, test.senderProduct)
			}
			requireEvent(t, operation)
		})
	}
}

func TestSendMessage_WhenAddresseeInvalid_ShouldRejectWithoutEvent(t *testing.T) {
	for _, to := range []string{
		"",
		"   ",
		"+ +",
		"DO",
		"@",
		"@DO@",
		"ALL@",
		"@DO@@Chat",
		"ALL@@Chat",
		"@DO@Chat@XDiary",
		"@D O",
		"@DO@X Diary",
		"ALL + @DO",
		"ALL@Chat + @DO@chat",
	} {
		t.Run(to, func(t *testing.T) {
			operation := sendMessage(t, messages.NewDefaultAnemicModel(uuid.New()), messages.CommandSendMessage, 100, "Chat", "@BE", to, "text")
			requireStatus(t, operation, result.Exception)
			requireReason(t, operation, "to")
			requireNoEvent(t, operation)
		})
	}
}
