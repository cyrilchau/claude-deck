# Hướng dẫn sử dụng claude-deck

claude-deck là một bảng việc chạy trên máy Mac của bạn. Ticket Jira được giao cho bạn hiện thành các thẻ. Từ một thẻ, bạn soạn prompt rồi bấm Execute: deck mở một phiên `claude` thật (Claude Code CLI) trong tmux và hiện terminal ngay trong trình duyệt. Deck theo dõi trạng thái từng phiên (đang chạy, chờ bạn, đã xong) và báo khi Claude cần bạn.

Mọi thứ chạy trên máy bạn, chỉ mở ở `127.0.0.1`. Token Jira nằm trong Keychain, không ghi ra file.

## 1. Yêu cầu

- macOS
- Go 1.25 và Node 24, để build
- tmux: `brew install tmux`
- Claude Code CLI (`claude`), đã đăng nhập và có trong `PATH` của login shell
- Tuỳ chọn: VS Code (mở code của thẻ), iTerm2 (mở thư mục của thẻ)

## 2. Cài đặt

1. Clone repo và build app vào `~/Applications`:

   ```sh
   git clone <url-repo> claude-deck && cd claude-deck
   make app && make install-app
   make install-tmux-host
   ```

   `make install-tmux-host` cài **Claude Deck Tmux.app**, một app nhỏ chạy nền (không hiện trên Dock) giữ tmux server riêng của deck. Nhờ app này, các phiên Claude luôn đọc được `~/Documents`, kể cả khi deck được bật từ một app khác rồi app đó khởi động lại. Nếu macOS hỏi cho phép Claude Deck Tmux truy cập Documents thì bấm **Allow**; chỉ cần một lần. Lệnh này chỉ build lại app khi nội dung app đổi, nên chạy lại bao nhiêu lần cũng được.

2. Cho lệnh `claude-deck` vào `PATH`. Không bắt buộc, nhưng các bước sau viết theo cách này:

   ```sh
   mkdir -p ~/.local/bin
   ln -sf ~/Applications/"Claude Deck.app"/Contents/Resources/claude-deck ~/.local/bin/claude-deck
   ```

3. Cài hook trạng thái. Hook báo về deck khi Claude đang chạy, chờ bạn hay đã thoát. Lần chạy đầu tiên, lệnh này cũng tạo file cấu hình `config.json`.

   ```sh
   claude-deck hooks install            # thêm --dry-run để xem trước thay đổi
   ```

   Lệnh này ghi vào `~/.claude/settings.json` và `settings.json` của từng profile `~/.claude-*` (xem mục 3). Nó giữ nguyên các thiết lập khác và sao lưu file cũ thành `settings.json.bak-<thời điểm>`.

4. Điền địa chỉ Jira của công ty vào khối `jira` trong `~/Library/Application Support/claude-deck/config.json`:

   ```json
   "baseUrl": "https://<tên-công-ty>.atlassian.net"
   ```

5. Tạo Jira API token tại <https://id.atlassian.com/manage-profile/security/api-tokens> và copy nó. Sau đó lưu vào Keychain; `<email>` là email Jira của bạn:

   ```sh
   security add-generic-password -U -s claude-deck-jira -a <email> -w "$(pbpaste)"
   ```

6. Mở **Claude Deck** từ `~/Applications` (hoặc Spotlight), hoặc chạy `claude-deck open`. Deck mở bằng trình duyệt mặc định ở <http://localhost:7777>. Nếu thiếu bước 4 hoặc 5, deck hiện màn **Connect Jira** chỉ cách làm tiếp.

## 3. Account Claude

Deck chạy `claude` theo account bạn chọn cho từng thẻ.

- **Chỉ dùng `~/.claude`**: deck có sẵn account **Default** và chạy `claude` y như bạn gõ trong terminal.
- **Nhiều profile** (mỗi profile là một thư mục `~/.claude-<tên>`, chạy qua `CLAUDE_CONFIG_DIR`): deck tự nhận mọi profile đã đăng nhập, lấy `<tên>` làm tên. Email đăng nhập hiện khi rê chuột lên tên. Để tạo profile mới:

  ```sh
  CLAUDE_CONFIG_DIR=~/.claude-work claude auth login --email ban@congty.vn
  claude-deck hooks install
  ```

  Profile mới hiện trong deck trong vòng một phút, hoặc ngay khi bạn quay lại tab deck; không cần khởi động lại.

- **"no hooks"** cạnh một account nghĩa là profile đó chưa có hook. Phiên chạy bằng account đó sẽ đứng ở *Starting* vì deck không biết Claude đang làm gì. Chạy `claude-deck hooks install` là hết.
- Khi đã có profile, account Default không hiện nữa. Muốn giữ nó, hoặc muốn đặt tên riêng cho profile, thì khai báo trong `config.json` (mục 7):

  ```json
  "accounts": [
    { "id": "default", "label": "Default", "configDir": "" },
    { "id": "work", "label": "Công ty", "configDir": "~/.claude-work" }
  ],
  "defaultAccount": "work"
  ```

## 4. Workspace

Workspace là thư mục chứa các repo bạn làm việc. Trong sidebar, bấm **+** cạnh *Workspaces*, chọn thư mục, đặt ID và mẫu tên nhánh (mặc định `feature/<KEY>-<slug>`). Deck tự tìm các repo git bên trong. Bấm tên workspace để xem các phiên của nó; menu **…** trên từng workspace để sửa mẫu nhánh, mở trong VS Code hoặc Terminal, hay gỡ workspace.

Nhánh gốc (ô **Root branch** trong Compose) mặc định là `master`. Repo dùng `main` thì sửa ô này cho thẻ; mẫu tên nhánh ticket thì đổi trong menu **…** của workspace.

## 5. savvy-flow (tuỳ chọn)

Nếu account của thẻ đã cài plugin **savvy-flow**, prompt của Execute sẽ bắt đầu bằng `/savvy-flow:savvy-flow` để Claude chạy theo quy trình đó. Nếu chưa cài, deck gửi prompt thường. Phần xem trước trong Compose luôn cho thấy đúng lệnh sẽ chạy.

Muốn ép bật hoặc tắt, thêm `"savvyFlow": true` hoặc `"savvyFlow": false` vào `config.json` rồi khởi động lại deck.

## 6. Dùng hằng ngày

### Board

- Bốn cột **Todo / Developing / Testing / Done** cho các ticket được giao cho bạn. Có lọc theo sprint hoặc backlog và ô tìm ticket.
- Sub-task gộp vào thẻ cha; epic không hiện.
- **Needs you** ở trên cùng liệt kê mọi phiên đang chờ bạn: hỏi quyền, chờ duyệt plan, hoặc đã xong lượt.
- **New ticket** tạo ticket Jira mới, có bước xác nhận.
- **Split into sub-tasks** (tab Overview của thẻ ticket): Claude đọc ticket và đề xuất sub-task `[BE]` / `[FE]` / `[QE]` (phần lớn chia 2-3); sửa, bỏ hoặc thêm dòng, rồi xác nhận để tạo trên Jira. BE/FE giao cho bạn, QE để trống.

### Soạn và chạy (drawer của thẻ)

- Tab **Compose**:
  - chọn account, workspace, mode;
  - chọn repo, nhánh gốc và nhánh ticket;
  - thêm thông tin, file và link tham khảo;
  - xem trước prompt;
  - bấm **Execute**.
- Execute chuyển ticket đang ở Todo sang Developing.
- **Isolate in worktrees**: mỗi thẻ có git worktree riêng trong `cardsDir`, nên nhiều thẻ chạy song song không giẫm lên nhau.
- **Mode**: Auto (mặc định), Ask before edits, Edit automatically, Plan mode, Bypass permissions. Bypass sẽ cảnh báo và hỏi lại trước khi chạy.
- Khi thẻ đang có phiên, nút Execute đổi thành **Restart**: dừng phiên cũ và chạy phiên mới với prompt hiện tại, có hỏi xác nhận.
- Thẻ ở Developing có nút **Ready for test**. **Move to…** chuyển sang trạng thái khác, có xác nhận.

### Terminal

- Gõ trực tiếp như terminal thường. **Shift+Enter** xuống dòng; **Enter** gửi.
- Lăn chuột để cuộn lịch sử (3 dòng mỗi nấc). Kéo chọn chữ thì Claude tự copy vào clipboard.
- **Cmd+click** lên link hoặc đường dẫn (rê chuột tới sẽ thấy gạch chân): link `http/https` mở tab mới; đường dẫn file (như `internal/x.go:42`) mở VS Code đúng dòng, không có VS Code thì hiện file trong Finder. Click thường vẫn đi vào Claude như cũ. Sau khi cập nhật deck, reload tab terminal đang mở để có tính năng này.
- **Stop**: Claude đang chờ ở ô nhập trống (*Your turn*) thì deck gõ `/exit` để Claude thoát gọn, không hỏi. Claude đang làm dở hoặc đang hỏi thì deck hỏi xác nhận rồi dừng ngay.
- **Resume**: mở lại phiên đã kết thúc, giữ nguyên hội thoại. Khung terminal của phiên đã kết thúc hiện vài tin nhắn cuối (của bạn và của Claude) để bạn biết phiên dừng ở đâu trước khi resume.
- **Start again** (màn Sessions): chạy lại phiên đã kết thúc từ cài đặt đã lưu của thẻ; chat chạy lại tin nhắn đầu. Có hỏi xác nhận, hội thoại cũ vẫn còn trong lịch sử của Claude.
- **Delete** (cạnh dòng Session trong drawer, hoặc trong màn Sessions): xoá các phiên của thẻ khỏi deck. Transcript của Claude vẫn còn, `claude --resume` vẫn tìm thấy.
- Màn **Sessions** gom mọi phiên (đang chờ bạn, đang chạy, đã kết thúc), hiện dạng tab hoặc lưới. Ở đây có thêm **Review**.
- Bấm một workspace ở sidebar để xem riêng các phiên của workspace đó, cả danh sách, tab lẫn lưới. **All sessions** để quay lại toàn bộ.

### Duyệt plan và review code

- Ở Plan mode, khi Claude gửi plan, bấm **Plan** trên thanh terminal (hoặc **Review plan** trong Needs you). Bấm số dòng để comment, rồi **Send feedback**: Claude nhận góp ý và sửa plan.
- **Review changes** (trong drawer) hiện diff của từng repo so với nhánh gốc: đánh dấu *Viewed*, comment theo dòng, rồi **Send to Claude**.

### Chat không cần ticket

**New chat** (trong sidebar hoặc màn Sessions) mở Claude trong một workspace, có thể kèm tin nhắn đầu. Đang xem một workspace thì workspace đó được chọn sẵn. Để trống tên thì chat tạm mang tên `<workspace> chat <n>`, rồi tự đổi sang tiêu đề Claude đặt cho cuộc trò chuyện sau lượt trả lời đầu tiên. Tên bạn tự đặt (lúc tạo hoặc bằng Rename) thì không bị đổi. Chat đổi tên hoặc xoá được trong màn Sessions.

### Debug mode

**New debug** (sidebar hoặc màn Sessions) mở một phiên dò bug `DEBUG-<n>`: chọn service, môi trường **Test/Prod**, mô tả bug (kèm mã Jira nếu có). Deck chỉ nạp credential của đúng profile đó từ `debug.env` rồi chạy Claude với skill `/ghn-debug`: Claude đọc pattern cũ trước, rồi log (Grafana cho cụm aligno; O2 cho online prod, Kibana cho online test), rồi query DB chỉ đọc. Trên prod, Claude không ghi gì; lệnh sửa data được đưa cho bạn chạy.

Cuối phiên, report nằm ở nút **Report** trên thanh terminal. Claude đề xuất pattern mới (hoặc cập nhật pattern cũ) và chỉ ghi khi bạn đồng ý; trang **Debug patterns** trong sidebar để xem, sửa, xoá.

Thiết lập một lần:

1. Thêm mục `debug` vào `config.json` rồi khởi động lại deck:
   ```json
   "debug": {
     "skill": "/ghn-debug",
     "services": [
       {"id": "aligno", "cluster": "aligno", "workspace": "aligno"},
       {"id": "hrm", "cluster": "online", "workspace": "hrm"},
       {"id": "candidate", "cluster": "online", "workspace": "candidate"},
       {"id": "eform", "cluster": "online", "workspace": "hrm"}
     ]
   }
   ```
2. Tạo `~/Library/Application Support/claude-deck/debug.env` và `chmod 600` nó (quyền khác thì deck từ chối). Mỗi dòng `<CỤM>_<ENV>_<TÊN>=giá trị`; phiên chỉ nhận biến của profile mình, bỏ tiền tố. Comment phải nằm trên dòng riêng (`#` cuối dòng bị tính vào giá trị); ký tự đặc biệt trong password của URI phải percent-encode (`@` → `%40`):
   ```
   # nên dùng user read-only; prod dùng replica
   ALIGNO_TEST_PG_URI=postgres://...
   ALIGNO_PROD_PG_URI=postgres://...
   ONLINE_TEST_HRM_MONGO_URI=mongodb://...
   ONLINE_TEST_KIBANA_USER=...
   ONLINE_TEST_KIBANA_PASSWORD=...
   ONLINE_PROD_HRM_MONGO_URI=mongodb://...
   ONLINE_PROD_O2_USER=...
   ONLINE_PROD_O2_PASSWORD=...
   ```
3. Grafana (cụm aligno) vẫn dùng Keychain như skill `ghn-grafana-logs`.
4. Chạy `~/.claude/bin/sync-claude-accounts.sh` để các account thấy skill `ghn-debug` và `ghn-online-logs`.

### Thông báo

Deck hiện thông báo macOS khi một phiên chuyển sang chờ bạn. Muốn tắt, đặt `"notify": false` trong `config.json`.

## 7. Dữ liệu và cấu hình

| Gì | Ở đâu |
|----|-------|
| Cấu hình | `~/Library/Application Support/claude-deck/config.json` (tạo ở lần chạy đầu) |
| Cơ sở dữ liệu | `~/Library/Application Support/claude-deck/deck.db` |
| Log | `~/Library/Logs/claude-deck.log` |
| Worktree của thẻ | `cardsDir`, mặc định `~/claude-deck/cards/<KEY>/` |
| File tham khảo của thẻ | `<workspace>/tasks/<KEY>/context/` |
| Credential debug | `~/Library/Application Support/claude-deck/debug.env` (chmod 600) |
| Report và pattern debug | `~/Library/Application Support/claude-deck/debug/` |

Các khoá trong `config.json`:
- `port`: mặc định 7777.
- `jira`: `baseUrl`, `keychainService`, `jql`.
- `accounts`, `defaultAccount`: tuỳ chọn, xem mục 3.
- `workspaces`: nên sửa từ sidebar.
- `cardsDir`, `notify`.
- `savvyFlow`: tuỳ chọn, xem mục 5.
- `debug`: tuỳ chọn, xem mục Debug mode.

Sửa `config.json` bằng tay xong thì khởi động lại deck để áp dụng. Workspace thêm từ sidebar và profile mới được tự nhận thì không cần khởi động lại.

## 8. Bật, tắt, tự chạy, gỡ cài đặt

- **Tắt**: nút *Stop deck* cuối sidebar, hoặc `claude-deck stop`. Các phiên Claude vẫn chạy trong tmux; mở lại deck là thấy.
- **tmux server của deck**: `claude-deck tmux-host status` cho biết server có chạy không, có bao nhiêu phiên và có đọc được Documents không. `claude-deck tmux-host stop` tắt server, **kết thúc mọi phiên** của deck; lần deck khởi động sau sẽ tự resume chúng. Deck tự bật lại server ở lần chạy phiên kế tiếp.
- **Restart / log out máy**: Claude Deck Tmux tự thoát và tắt các phiên, không chặn restart. Lần mở deck tiếp theo, deck tự resume các phiên bị ngắt (phiên bạn đã Stop thì không). Muốn resume ngay khi đăng nhập thì chạy `claude-deck install` một lần.
- **Sau khi `brew upgrade tmux`**: chạy `claude-deck tmux-host stop` rồi resume các phiên, vì server bản cũ không nói chuyện được với tmux bản mới.
- **Tự chạy khi đăng nhập máy** (tuỳ chọn): `claude-deck install`. Gỡ bằng `claude-deck uninstall`. `claude-deck status` cho biết deck đang chạy theo kiểu nào.
- **Cập nhật** lên bản mới:
  1. `git pull`;
  2. `make app && make install-app && make install-tmux-host`;
  3. `claude-deck stop && claude-deck open`.
- **Gỡ hẳn**:

  ```sh
  claude-deck hooks uninstall
  claude-deck uninstall
  claude-deck tmux-host stop
  rm -rf ~/Applications/"Claude Deck.app" ~/Applications/"Claude Deck Tmux.app" ~/Library/Application\ Support/claude-deck
  security delete-generic-password -s claude-deck-jira
  ```

## 9. Xử lý sự cố

- **Phiên đứng ở Starting, hoặc account có "no hooks"**: chạy `claude-deck hooks install`, rồi Restart hoặc Resume phiên.
- **Deck báo chưa kết nối Jira**: thiếu `jira.baseUrl` trong `config.json` (bước 4 ở mục 2), hoặc token chưa có trong Keychain hay đã hết hạn (bước 5).
- **Cổng 7777 đã bị dùng**: đổi `port` trong `config.json`, chạy lại `claude-deck hooks install` (hook gọi về theo cổng), rồi khởi động lại deck.
- **Phiên thoát ngay ("exited immediately")**: `claude` hoặc `tmux` không có trong `PATH` của login shell. Deck chạy phiên bằng `zsh -il`, nên hãy kiểm tra bằng `zsh -ilc 'which claude tmux'`.
- **Thẻ báo "the tmux host cannot read …"**: tmux server của deck chưa có quyền đọc thư mục đó. Mở System Settings › Privacy & Security › Files and Folders, bật Documents cho **Claude Deck Tmux**, rồi chạy lại. `claude-deck tmux-host status` cho biết quyền hiện tại.
- **Resume báo "never started a conversation"** (trước đây là pane chết với "No conversation found with session ID"): phiên chết trước khi Claude ghi transcript, nên không có gì để resume. Bấm **Start again** trong màn Sessions, hoặc Execute trong thẻ.
- **Xem log**: `tail -f ~/Library/Logs/claude-deck.log`.
