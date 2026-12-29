export const language = (() => {
  try {
    return localStorage.getItem("aithru:locale") || "zh-CN";
  } catch {
    return "zh-CN";
  }
})();
const column = { "en-US": 0, "ja-JP": 1 }[language];
const labels = {
  "AI通 · 团队自己的 AI 工作台": [
    "Aithru · Your team’s AI workspace",
    "Aithru · チーム専用の AI ワークスペース",
  ],
  网站导航: ["Main navigation", "メインナビゲーション"],
  工作演示: ["Demo", "デモ"],
  应用: ["Apps", "アプリ"],
  部署方式: ["Setup", "導入方法"],
  常见问题: ["FAQ", "よくある質問"],
  登录: ["Sign in", "ログイン"],
  预约演示: ["Book a demo", "デモを予約"],
  语言: ["Language", "言語"],
  切换深浅色: ["Switch between light and dark mode", "ライト・ダークモード切替"],
  菜单: ["Menu", "メニュー"],
  "Cloud 管理员登录": ["Cloud admin sign-in", "Cloud 管理者ログイン"],
  回到顶部: ["Back to top", "トップへ"],

  "团队自己的 AI 工作台": ["Your team’s AI workspace", "チーム専用の AI ワークスペース"],
  团队自己的: ["Your team’s", "チームの"],
  "AI 工作台": ["AI space", "AI デスク"],
  "AI通运行在团队自己的设备上。": [
    "Aithru runs on your own hardware.",
    "Aithru はチームの機器で動きます。",
  ],
  看工作演示: ["Watch the demo", "デモを見る"],
  在知识里查开幕时间: ["Find the opening time in Search", "検索で開幕時刻を調べる"],
  智能体整理的筹展周报: ["Weekly report by Agent", "AI がまとめた準備週報"],
  在文页里写开幕通知: ["Draft an opening notice in Docs", "文書で開幕のお知らせを書く"],
  "打开 4 月 18 日的日程": ["Open the April 18 schedule", "4 月 18 日の予定を開く"],
  五个应用: ["Five apps", "5 つのアプリ"],
  浏览云盘: ["Explore Drive", "ドライブを見る"],
  浏览知识: ["Explore Search", "検索を見る"],
  浏览智能体: ["Explore Agent", "AI エージェントを見る"],
  浏览文页: ["Explore Docs", "文書を見る"],
  浏览日程: ["Explore Agenda", "予定を見る"],
  进入春季展览现场: ["Visit the spring exhibition", "春の展覧会の会場へ"],
  "美术馆混凝土展厅中的红色织物装置，展览场景示意": [
    "A red fabric installation in a concrete gallery, shown as an example",
    "コンクリートの展示室に赤い布を使った作品を展示したイメージ",
  ],

  "周六十点开幕，": ["Doors at 10.", "土曜10時開幕。"],
  "我们几点到？": ["And the crew?", "集合は何時？"],
  翻开策展例会纪要: ["Read the meeting notes", "企画会議の議事録を読む"],
  "十点，": ["Doors open ", "10時に"],
  "是开幕时间。": ["at 10 am.", "開幕。"],
  "在「知识」里查开幕时间，能找到例会纪要。": [
    "Find the opening time in the notes.",
    "開幕時刻で議事録を検索。",
  ],
  "筹备组几点到？再翻一页看通知。": ["Staff arrival? Read the notice.", "集合時刻は次の案内に。"],
  查看搜索结果: ["View results", "検索結果を見る"],
  "提前一小时。": ["An hour early.", "1時間前に集合。"],
  "在「文页」写一份给同事的开幕通知。": ["Write a team notice in Docs.", "文書で開幕の案内を作成。"],
  "集合时间、入口和分工，大家一看就清楚。": [
    "List arrival time, entry and roles.",
    "集合時刻、入口、分担を明記。",
  ],
  查看通知原文: ["Read the notice", "お知らせを読む"],
  "九点，现场见。": ["See you at 9.", "9時に現地で。"],
  布展组检查灯光与展签: ["Crew checks lights and labels", "設営班が照明と解説札を確認"],
  策展组摆放导览手册: ["Curators set out guidebooks", "企画班がガイドを配布台へ"],
  接待组引导观众入场: ["Ushers welcome visitors", "受付が来場者を案内"],
  策展人带队参观: ["Curator’s tour", "学芸員のギャラリーツアー"],
  下午场公众导览: ["Afternoon public tour", "午後の一般向けツアー"],
  打开当天日程: ["View schedule", "予定を見る"],
  看筹展周报: ["Read report", "週報を読む"],
  向下滚动: ["Scroll down", "下へスクロール"],
  浏览应用: ["Explore apps", "アプリを見る"],
  暂停自动演示: ["Pause demo", "デモを一時停止"],
  继续自动演示: ["Resume demo", "デモを再開"],
  暂停: ["Pause", "一時停止"],
  继续: ["Resume", "再開"],
  开幕通知: ["Opening notice", "開幕のお知らせ"],

  "一个工作台，五个应用": ["One workspace, five apps", "1 つのワークスペースに 5 つのアプリ"],
  工作台: ["Workspace", "ホーム"],
  云盘: ["Drive", "ドライブ"],
  知识: ["Search", "検索"],
  智能体: ["Agent", "AI"],
  文页: ["Docs", "文書"],
  日程: ["Agenda", "予定"],
  工作台总览: ["Workspace", "ホームを見る"],
  "展厅平面图，": ["Which plan", "展示室の図面、"],
  "用哪一版？": ["is current?", "どれが最新？"],
  "把图纸、纪要和流程表放在同一个文件夹。": [
    "Keep plans, notes and schedules together. ",
    "図面、議事録、進行表をひとつのフォルダに。",
  ],
  "发图前，先核对文件大小和修改时间。": [
    "Check the file size and date before sending.",
    "送る前にサイズと更新日時を確認します。",
  ],
  查看云盘界面: ["View Drive", "ドライブを見る"],
  "几点开幕？": ["When do", "開幕は何時？"],
  "查一下原文。": ["we open?", "原文を確認。"],
  "在「知识」里直接提问，找到策展例会纪要。": [
    "Ask when the exhibition opens. ",
    "検索で質問して、企画会議の議事録を探します。",
  ],
  "打开原文，核对开幕时间和展厅位置。": [
    "Check the time and venue in the meeting notes.",
    "原文を開き、開幕の時刻と会場を確認します。",
  ],
  查看知识界面: ["View Search", "検索を見る"],
  "两份纪要，": ["Two meetings.", "2回の会議を"],
  "一份周报。": ["One report.", "週報に。"],
  "让智能体整理策展组和布展组的会议记录，": [
    "Agent combines both teams’ notes ",
    "AI が企画班と設営班の議事録を整理し、",
  ],
  "把开幕当天的时间、任务和分工列成表。": [
    "into a table of opening day tasks and roles.",
    "開幕日の時間、作業、担当を表にまとめます。",
  ],
  查看智能体界面: ["View Agent", "AI を見る"],
  "从哪个门进？": ["Which door?", "入口はどこ？"],
  "写进通知里。": ["Tell the team.", "案内に明記。"],
  "在「文页」写好开幕通知，告诉同事几点到、": [
    "Use Docs to tell staff when to arrive, ",
    "文書で開幕のお知らせを作成。集合時刻、",
  ],
  "从哪里进、在哪儿领工作证。": [
    "where to enter and where to pick up badges.",
    "入口、スタッフ証の受け取り場所を伝えます。",
  ],
  查看文页界面: ["View Docs", "文書を見る"],
  "开幕这天，": ["Opening day", "開幕当日は"],
  "从九点开始。": ["starts at 9.", "9時から。"],
  "上午检查展厅、接待观众，下午还有导览。": [
    "Morning setup, visitors, afternoon tours. ",
    "午前は会場点検と受付、午後はガイドツアー。",
  ],
  "打开日程，按时间查看每一场安排。": [
    "Open Agenda to see the day in order.",
    "予定を開くと、当日の流れを確認できます。",
  ],
  查看日程界面: ["View Agenda", "予定を見る"],
  查看应用界面: ["View app screenshot", "アプリ画面を見る"],
  切换应用: ["Switch apps", "アプリを切り替える"],
  上一个应用: ["Previous app", "前のアプリ"],
  下一个应用: ["Next app", "次のアプリ"],
  返回工作演示: ["Back to demo", "デモに戻る"],
  查看部署方式: ["View setup options", "導入方法を見る"],
  播放应用演示: ["Play app demo", "アプリのデモを再生"],
  暂停应用演示: ["Pause app demo", "アプリのデモを一時停止"],
  播放演示: ["Play", "再生"],
  暂停演示: ["Pause", "一時停止"],

  提问: ["Ask a question", "質問"],
  应用目录: ["App directory", "アプリ一覧"],
  网格: ["Grid", "グリッド"],
  列表: ["List", "一覧"],
  搜索: ["Results", "検索結果"],
  正文: ["Preview", "本文"],
  筹展周报: ["Weekly report", "準備週報"],
  时间表: ["Schedule", "時間割"],
  详情: ["Details", "詳細"],
  示例数据: ["Sample data", "サンプル"],
  上一张: ["Previous screenshot", "前の画面"],
  下一张: ["Next screenshot", "次の画面"],
  关闭: ["Close", "閉じる"],

  "在办公室，也在展厅。": ["From office to gallery.", "オフィスでも、会場でも。"],
  "工作台部署在团队自己的设备上。": [
    "Host your workspace on your own hardware.",
    "チームの機器にワークスペースを設置します。",
  ],
  只在内网用: ["Local access", "社内から使う"],
  "同事连上团队的局域网，打开内网地址，用已有的账号登录工作台。只在办公室使用，可以不开通公网访问。": [
    "Connect to the team network, open the local address and sign in with your existing account. If everyone works on site, you can leave remote access off.",
    "社内ネットワークに接続し、社内用のアドレスを開いて、いつものアカウントでログインします。社内でのみ使う場合は、外部アクセスの設定は不要です。",
  ],
  在外也能用: ["Remote access", "外出先から使う"],
  "管理员将组织的网关接入 Cloud。成员用邀请链接添加组织，就能在展厅用原来的账号进入同一个工作台。": [
    "An admin connects your gateway to Cloud. Follow the invitation link to add your organization. You can then sign in to the same workspace from the gallery with your usual account.",
    "管理者が組織のゲートウェイを Cloud に接続します。招待リンクで組織を追加すると、展示会場からもいつものアカウントで同じワークスペースに入れます。",
  ],
  内网访问示意图: ["Local access diagram", "社内接続の仕組み"],
  "从外部经 Cloud 访问团队工作台": [
    "Remote access to the workspace via Cloud",
    "Cloud 経由で社外から利用",
  ],
  通过内网访问团队工作台: ["Local access to the workspace", "社内ネットワーク経由で利用"],
  办公室电脑: ["Office PC", "社内の PC"],
  展厅电脑: ["Gallery PC", "会場の PC"],
  团队设备: ["Team server", "チームの機器"],

  "可以先看看实际的应用吗？": ["Can I see the apps first?", "導入前にアプリの画面を見られますか？"],
  "可以。": ["Yes. Open the ", "はい。"],
  应用展示: ["app demo", "アプリ紹介"],
  "里有桌面和手机界面，点开可以放大。筹展故事使用虚构的示例资料。": [
    " to enlarge desktop and mobile screenshots. The exhibition uses fictional sample data.",
    "でパソコンとスマートフォンの画面を拡大してご覧いただけます。展覧会の資料は架空のものです。",
  ],
  "AI通能查到哪些资料？": ["What can Aithru search?", "どんな資料を検索できますか？"],
  "取决于团队接入了哪些应用，以及你在应用里能查看哪些内容。可以打开搜索结果中的正文预览，核对具体出处。":
    [
      "Results depend on the apps your team connects and what you can access in each one. Open a result to preview the source.",
      "チームが連携しているアプリと、各アプリで閲覧できる範囲によります。検索結果から本文を開いて出典を確認できます。",
    ],
  "只在办公室使用，需要连接公网吗？": [
    "Do we need internet access at the office?",
    "オフィスだけで使う場合もインターネット接続は必要ですか？",
  ],
  "可以只用局域网。团队的工作台和网关正常运行时，同事通过内网地址就能登录。": [
    "You can sign in over the local network alone, as long as your team’s workspace and gateway are running.",
    "社内ネットワークだけでログインできます。ワークスペースとゲートウェイが稼働していれば、社内用のアドレスからアクセスできます。",
  ],
  "第一次在外面登录，要准备什么？": [
    "How do I sign in remotely for the first time?",
    "初めて外出先からログインするには？",
  ],
  "先确认组织已开通公网访问。打开管理员发来的邀请链接或扫描二维码，确认添加组织，再使用邮箱或工号和密码登录。":
    [
      "Check that your organization has enabled remote access. Open the admin’s invitation link or scan the QR code, add your organization, then enter your email or staff ID and password.",
      "組織で外部アクセスが有効になっていることを確認します。管理者からの招待リンクか QR コードで組織を追加し、メールアドレスまたは社員番号とパスワードでログインします。",
    ],
  "怎么预约团队演示？": ["How do I book a team demo?", "チーム向けのデモを予約するには？"],
  "留下工作邮箱，也可以写下你想了解的场景，团队会通过邮件联系你确认时间。": [
    "Leave your work email and tell us what you’d like to see. We’ll email you to arrange a time. ",
    "勤務先のメールアドレスを入力してください。ご希望の使い方も記入できます。日程はメールでご連絡します。",
  ],
  "换一个你们的项目试试。": ["Try it on your own project.", "次はチームのプロジェクトで。"],

  "留下工作邮箱，我们会联系你确认演示时间。": [
    "We’ll email you to arrange a time.",
    "日程調整のため、勤務先のメールにご連絡します。",
  ],
  工作邮箱: ["Work email", "勤務先のメールアドレス"],
  "称呼（选填）": ["Name (optional)", "お名前（任意）"],
  "怎么称呼你？": ["Your name", "お名前"],
  "想了解的内容（选填）": ["What would you like to see? (optional)", "ご相談内容（任意）"],
  "例如，如何让团队一起查找会议纪要？": [
    "For example, how can our team find meeting notes?",
    "例：チームで議事録を検索するには？",
  ],
  提交预约: ["Request a demo", "予約を送信"],
  "预约已收到，我们会通过邮件联系你。": [
    "Request received. We’ll be in touch by email.",
    "受付完了。メールでご連絡します。",
  ],
  "提交失败，请稍后重试。": [
    "We couldn’t send your request. Please try again later.",
    "送信できませんでした。しばらくしてからもう一度お試しください。",
  ],
  "提交过于频繁，请稍后重试。": [
    "Too many requests. Please try again later.",
    "送信回数が多すぎます。しばらくしてからもう一度お試しください。",
  ],
  "请检查工作邮箱和填写内容。": [
    "Check your work email and the details you entered.",
    "勤務先のメールアドレスと入力内容をご確認ください。",
  ],
};

export function translate(text) {
  return labels[text]?.[column] ?? text;
}
if (column !== undefined) {
  document.documentElement.lang = language;
  document.title = translate(document.title);
  const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
  while (walker.nextNode()) {
    const node = walker.currentNode;
    const key = node.data.trim();
    // Keep the exhibition props in the same language as the product screenshots.
    if (labels[key] && !node.parentElement.closest("#fragments,[lang=zh-CN]"))
      node.data = node.data.replace(key, translate(key));
  }
  for (const attr of ["aria-label", "placeholder", "alt", "title"]) {
    for (const el of document.querySelectorAll("[" + attr + "]"))
      el.setAttribute(attr, translate(el.getAttribute(attr)));
  }
}
