// The example screenshots are kept in their original language.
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
  产品: ["Product", "製品"],
  平台与应用: ["Apps", "アプリ"],
  常见问题: ["FAQ", "よくある質問"],
  "登录我的 Aithru": ["Sign in to Aithru", "ログイン"],
  团队自己的: ["Your team’s", "チーム専用の"],
  "AI 工作台": ["AI workspace", "AI ワークスペース"],
  "AI通运行在你的设备上，": [
    "Aithru runs on your own hardware. ",
    "Aithru は自社の機器で動作し、",
  ],
  "帮团队查资料、写文档、排日程。": [
    "Find files, write documents and plan your day.",
    "資料探し、文書作成、日程管理を支援します。",
  ],
  预约演示: ["Book a demo", "デモを予約"],
  示例: ["Demo", "例"],
  查资料: ["Find files", "資料検索"],
  写周报: ["Report", "週報作成"],
  排日程: ["Schedule", "日程管理"],
  "春季展览，最后定在哪天开幕？": [
    "When does the spring exhibition open?",
    "春の展覧会はいつ開幕？",
  ],
  "4 月 18 日，周六上午 10 点。": [
    "Saturday, April 18 at 10 am.",
    "4 月 18 日（土）午前 10 時です。",
  ],
  策展例会纪要: ["Curatorial meeting notes", "企画会議の議事録"],
  "帮我写两句本周的筹展进展。": [
    "Sum up this week’s preparations.",
    "今週の準備状況をまとめて。",
  ],
  "开幕时间已定，展厅动线已确认。": [
    "Opening time set. Visitor route confirmed.",
    "開幕時刻と会場の動線が決まりました。",
  ],
  查看周报草稿: ["Read draft", "週報の下書き"],
  "开幕当天上午有哪些安排？": [
    "What’s on the opening morning?",
    "開幕日の午前の予定は？",
  ],
  "9 点检查展厅，10 点开幕。": [
    "9 am hall check, 10 am opening.",
    "9 時に会場確認、10 時に開幕です。",
  ],
  查看当天安排: ["View agenda", "当日の予定"],
  放大查看: ["Enlarge", "拡大表示"],
  "Cloud 管理员登录": ["Cloud admin login", "Cloud 管理者ログイン"],
  工作台: ["Home", "ホーム"],
  云盘: ["Drive", "ドライブ"],
  知识: ["Search", "検索"],
  智能体: ["Agent", "AI"],
  文页: ["Docs", "文書"],
  日程: ["Agenda", "予定"],
  "还没有 Aithru，可以先试试吗？": [
    "Can I try Aithru first?",
    "導入前に試せますか？",
  ],
  "可以。首页的三个示例都能直接体验，无需登录。": [
    "Yes. Explore all three examples without signing in.",
    "ログインせずに 3 つの例を試せます。",
  ],
  "想了解团队怎么用，也可以预约一次演示。": [
    "Book a demo to see how your team could use it.",
    "チームでの使い方はデモでご紹介します。",
  ],
  "AI通能查阅哪些资料？": [
    "What can Aithru search?",
    "どんな資料を検索できますか？",
  ],
  "取决于组织接入的应用和你在其中的访问权限。": [
    "It depends on your connected apps and access rights.",
    "組織の連携アプリとアクセス権限によります。",
  ],
  "这里的展览资料都是为演示准备的虚构示例。": [
    "The exhibition materials are fictional examples.",
    "展覧会の資料はデモ用の架空のものです。",
  ],
  "怎样登录我自己的 Aithru？": ["How do I sign in?", "ログインするには？"],
  "点右上角的「登录我的 Aithru」，选择或添加你的组织。": [
    "Select Sign in to Aithru and choose or add your organization.",
    "右上からログインし、組織を選択または追加します。",
  ],
  "再用邮箱或工号和密码登录。": [
    "Enter your email or staff ID and password.",
    "メールまたは社員番号とパスワードを入力します。",
  ],
  "留下工作邮箱，我们会联系你确认演示时间。": [
    "We’ll email you to arrange a time.",
    "日程調整のため、勤務先のメールにご連絡します。",
  ],
  工作邮箱: ["Work email", "勤務先のメール"],
  "称呼（选填）": ["Name (optional)", "お名前（任意）"],
  "怎么称呼你？": ["Your name", "お名前"],
  "想了解的内容（选填）": [
    "What would you like to see? (optional)",
    "ご相談内容（任意）",
  ],
  "例如，如何让团队一起查找会议纪要？": [
    "For example, finding meeting notes together",
    "例：チームで議事録を検索するには？",
  ],
  提交预约: ["Request demo", "予約を送信"],
  "预约已收到，我们会通过邮件联系你。": [
    "Received. We’ll be in touch by email.",
    "受付完了。メールにてご連絡します。",
  ],
  "提交失败，请稍后重试。": [
    "Please try again later.",
    "後でもう一度お試しください。",
  ],
  语言: ["Language", "言語"],
  切换深浅色: ["Toggle theme", "テーマ切替"],
  菜单: ["Menu", "メニュー"],
  重播示例: ["Replay", "再生"],
  选择应用: ["Choose an app", "アプリ選択"],
  关闭: ["Close", "閉じる"],
  上一幕: ["Previous", "前へ"],
  下一幕: ["Next", "次へ"],
  返回轮播: ["Back", "戻る"],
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
    if (labels[key]) node.data = node.data.replace(key, translate(key));
  }
  for (const attr of ["aria-label", "placeholder"]) {
    for (const el of document.querySelectorAll("[" + attr + "]"))
      el.setAttribute(attr, translate(el.getAttribute(attr)));
  }
}
