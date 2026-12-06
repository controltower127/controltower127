// Package disclosure is the canonical, versioned text of what each transport
// does with the operator's data. The bridge serves these strings and the UI
// renders them verbatim — it never retypes them (PRD F-702).
//
// Korean is the source of truth (the operator's language); the English line is
// the translation. Changing either word bumps Version, and an upgrade that
// changes the sentence asks for acknowledgement again.
package disclosure

// Version is the catalogue version, bumped whenever any string below changes.
const Version = 1

// String is one transport's disclosure in both languages.
type String struct {
	Version int    `json:"disclosure_version"`
	KO      string `json:"ko"`
	EN      string `json:"en"`
}

// LocalWeb, LANApp and Telegram are the three doors of v0.3.
var (
	LocalWeb = String{
		KO: "이 PC(127.0.0.1)에서만 접속할 수 있습니다. 외부 네트워크로 데이터가 나가지 않습니다.",
		EN: "Reachable only from this PC (127.0.0.1). No data leaves this machine over the network.",
	}
	LANApp = String{
		KO: "같은 와이파이(로컬 IP) 또는 개인 Tailscale 터널 안에서만 연결됩니다. 공용 인터넷에 포트를 열지 않습니다.",
		EN: "Connects only inside the same Wi-Fi (local IP) or your own Tailscale tunnel. No port is opened to the public internet.",
	}
	Telegram = String{
		KO: "알림과 명령이 Telegram 공식 서버를 거쳐 전달됩니다. 민감한 코드·로그 본문은 요약/마스킹하며, 설정 시 본인 Telegram User ID 허용 목록(allowlist)을 필수로 등록해야 합니다.",
		EN: "Notifications and commands pass through Telegram's official servers. Sensitive code and log bodies are summarized/masked, and you must register your own Telegram user ID on the allowlist before it will work.",
	}
)

func init() {
	LocalWeb.Version, LANApp.Version, Telegram.Version = Version, Version, Version
}

// GuideStep is one numbered step of a transport's guide (F-703/F-704).
type GuideStep struct {
	N  int    `json:"n"`
	KO string `json:"ko"`
	EN string `json:"en"`
}

// LocalWebGuide is two lines because the local page has nothing to install.
var LocalWebGuide = []GuideStep{
	{N: 1, KO: "이 PC에서 http://127.0.0.1:8787 을 엽니다. 페어링도, 폰도 필요 없습니다.",
		EN: "Open http://127.0.0.1:8787 on this PC. No pairing, no phone."},
}

// LANAppGuide is the paired app's path, including the failures people hit.
var LANAppGuide = []GuideStep{
	{N: 1, KO: "폰에 ControlTower127 앱을 설치합니다.", EN: "Install the ControlTower127 app on the phone."},
	{N: 2, KO: "앱에서 QR 또는 토큰으로 이 PC와 페어링합니다.", EN: "Pair with this PC by QR or token in the app."},
	{N: 3, KO: "같은 와이파이(호스트 LAN IP) 또는 Tailscale 테일넷 이름을 고릅니다. 폰과 PC가 다른 와이파이·VPN이면 연결되지 않습니다.",
		EN: "Pick the same Wi-Fi (the host's LAN IP) or the Tailscale tailnet name. Phone and PC on different Wi-Fi or VPN will not connect."},
}

// TelegramGuide is the six-step path from @BotFather to `connected` (F-703).
var TelegramGuide = []GuideStep{
	{N: 1, KO: "@BotFather 에서 /newbot → 이름 → 봇 토큰을 받습니다.", EN: "@BotFather /newbot → name → copy the bot token."},
	{N: 2, KO: "토큰을 `ct127 setup telegram` 에 붙여 넣습니다(소유자 전용 파일에 저장, config.toml 에는 넣지 않음).",
		EN: "Paste the token into `ct127 setup telegram` (owner-only file, never config.toml)."},
	{N: 3, KO: "t.me/<봇> 을 열고 /start 를 보냅니다. 봇은 먼저 말을 걸 수 없으므로 이 단계는 항상 직접 해야 합니다.",
		EN: "Open t.me/<bot> and send /start. A bot cannot start a conversation, so this step is always yours."},
	{N: 4, KO: "봇이 숫자 User ID 를 답합니다(/whoami).", EN: "The bot answers with your numeric user ID (/whoami)."},
	{N: 5, KO: "`ct127 setup telegram --add <id>` 로 허용 목록에 등록합니다. 등록 전에는 폴링하지 않습니다.",
		EN: "Register it with `ct127 setup telegram --add <id>`. Nothing is polled before this."},
	{N: 6, KO: "봇이 테스트 메시지를 보내고 브릿지가 connected 를 보고합니다.", EN: "The bot sends one test message and the bridge reports connected."},
}
