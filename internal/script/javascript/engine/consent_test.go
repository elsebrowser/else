package engine

import (
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/script/protocol"
	"golang.org/x/net/html"
)

const oneTrust = `<div id="onetrust-banner-sdk"><button type=button id="onetrust-reject-all-handler">Reject all</button><button id=accept>Accept</button></div>`
const botBanner = `<div id=CybotCookiebotDialog><button id=CybotCookiebotDialogBodyButtonDecline>Deny</button><button id=accept>Accept</button></div>`
const provider = `
let rejects=0,accepts=0;
let closed=document.cookie.includes("choice=no");
window.OneTrust={IsAlertBoxClosed:()=>closed,GetDomainData:()=>({Groups:[{Status:"always active",CustomGroupId:"C0001"},{Status:"inactive",CustomGroupId:"C0002"}]})};
window.Cookiebot={hasResponse:closed,declined:false,consent:{necessary:true,preferences:false,statistics:false,marketing:false}};
document.querySelector("#accept").onclick=()=>accepts++;
const button=document.querySelector("button");
button.onclick=e=>{
 if(e.isTrusted)throw Error("trusted event");
 rejects++;
 closed=true;
 window.OnetrustActiveGroups=",C0001,";
 Cookiebot.hasResponse=Cookiebot.declined=true;
 document.cookie="choice=no; Path=/; Secure";
};
`

func TestCookieRefusal(t *testing.T) {
	for _, tc := range []struct {
		name, markup, extra, want string
		count                     int
	}{
		{"OneTrust", oneTrust, "", "rejected", 1},
		{"Cookiebot", botBanner, "", "rejected", 1},
		{"translated", strings.Replace(oneTrust, "Reject all", "Tout refuser", 1), "", "rejected", 1},
		{"ambiguous", strings.Replace(oneTrust, "Reject all", "Accept", 1), "", "", 0},
		{"previous", oneTrust, "closed=true", "", 0},
		{"prior bot", botBanner, "Cookiebot.hasResponse=true", "", 0},
		{"hidden", strings.Replace(oneTrust, "type=button", "hidden", 1), "", "", 0},
		{"disabled", strings.Replace(oneTrust, "type=button", "disabled", 1), "", "", 0},
		{"duplicate", oneTrust + oneTrust, "", "", 0},
		{"unrelated", "<button>Reject all</button><button id=accept>Accept</button>", "", "", 0},
		{"submit", "<form>" + oneTrust + "</form>", "", "", 0},
		{"unknown provider", oneTrust, "window.OneTrust=undefined", "", 0},
		{"removed", oneTrust, "button.onclick=()=>{rejects++;button.remove()}", "attempted", 1},
		{"partial", botBanner, "Cookiebot.consent.marketing=true", "attempted", 1},
		{"partial OT", oneTrust, `button.onclick=()=>{rejects++;closed=true;window.OnetrustActiveGroups=",C0001,C0002,"}`, "attempted", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := startSession(t, tc.markup, provider+tc.extra)
			for i := range 2 {
				turn, err := s.Turn(t.Context(), protocol.Event{Tick: true, CookieCheck: true}, nil)
				if err != nil || turn.CookieOutcome != tc.want || turn.OpenTab != "" {
					t.Fatalf("turn %d: %+v %v", i, turn, err)
				}
			}
			v, err := s.workers.page.ask(t.Context(), "test.js", "String(rejects)+':'+accepts")
			if err != nil || v.String() != []string{"0:0", "1:0"}[tc.count] {
				t.Fatalf("reject:accept %v %v", v, err)
			}
		})
	}
}

func TestCookieRefusalReload(t *testing.T) {
	cookie := "login=yes"
	writes := 0
	for _, want := range []string{"rejected", ""} {
		root, _ := html.Parse(strings.NewReader(oneTrust))
		s, err := Start(t.Context(), protocol.Inline([]string{provider}), root, protocol.Window{Cookies: true, URL: "https://example.org/", FetchLimit: 5}, func(err error) { t.Error(err) }, nil, func(q protocol.FetchRequest) *content.FetchResponse {
			switch q.Cookie {
			case "get":
				return &content.FetchResponse{Body: []byte(cookie)}
			case "set":
				writes++
				cookie += "; " + strings.SplitN(string(q.Body), ";", 2)[0]
			default:
				t.Error("unexpected request")
			}
			return &content.FetchResponse{Status: 200}
		})
		if err != nil {
			t.Fatal(err)
		}
		turn, err := s.Turn(t.Context(), protocol.Event{Tick: true, CookieCheck: true}, nil)
		if err != nil || turn.CookieOutcome != want || cookie != "login=yes; choice=no" || writes != 1 {
			t.Fatalf("%+v %v cookie %q writes %d", turn, err, cookie, writes)
		}
	}
}
