export const apps = [
  ["工作台", "login-assets/logo"],
  ["云盘", "drive"],
  ["知识", "knowledge"],
  ["智能体", "agent"],
  ["文页", "page"],
  ["日程", "agenda"],
];

export const desktop = [
  [
    "platform",
    0,
    "春季展览\n哪天开幕？",
    "记不清是哪次会上定的？\n打开工作台，直接把问题交给 AI通。",
  ],
  [
    "directory",
    0,
    "一个工作台\n五个应用",
    "点「浏览应用」，打开云盘找图纸，\n或进入文页，接着写昨天的通知。",
  ],
  [
    "drive",
    1,
    "把筹展资料\n放在一起",
    "纪要、图纸和流程表都放进云盘。\n按图标浏览，或直接搜索文件名。",
  ],
  [
    "drive-list",
    1,
    "发图前先看\n修改时间",
    "切到列表，核对文件大小和修改日期，\n确认发给布展组的是最新版。",
  ],
  [
    "knowledge-list",
    2,
    "忘了文件名，\n也能找到答案",
    "在「统一搜索」里问开幕时间，\n同时找到纪要和流程表里的原话。",
  ],
  [
    "knowledge",
    2,
    "对照原文，\n确认开幕时间",
    "点「查看正文」，核对纪要里的安排。\n上午 10 点开幕，10:30 开始导览。",
  ],
  [
    "agent",
    3,
    "把两份纪要\n写成一份周报",
    "让智能体整理本周进展，再把当天的\n时间、事项和负责人列成一张表。",
  ],
  [
    "write",
    4,
    "写好一份\n开幕通知",
    "把到场时间、入口和领证地点写清楚。\n确认无误后，点右上角分享给同事。",
  ],
  [
    "agenda",
    5,
    "开幕前，\n留一小时检查",
    "在时间轴上看周六的安排。\n9 点检查展厅，10 点准时开幕。",
  ],
  [
    "agenda-details",
    5,
    "出发前，\n再看一眼日程",
    "点开日程，确认时间和地点。\n4 月 18 日上午 10 点，一层东展厅。",
  ],
];

export const mobile = [
  [
    "mobile-platform",
    0,
    "从一个问题开始",
    "在工作台直接问 AI通，春季展览定在哪天开幕？",
  ],
  [
    "mobile-drive",
    1,
    "把筹展资料放在一起",
    "在云盘里，按图标区分会议纪要、平面图和流程表。",
  ],
  [
    "mobile-knowledge",
    2,
    "用问题搜资料",
    "输入一个问题，先读摘要，再点「查看正文」。",
  ],
  [
    "mobile-knowledge-reader",
    2,
    "对照原文，确认时间",
    "点「预览源文件」，打开云盘里的策展例会纪要。",
  ],
  [
    "mobile-agent",
    3,
    "把两份纪要写成周报",
    "先读本周进展，再按时间核对开幕当天的分工。",
  ],
  [
    "mobile-write",
    4,
    "写一份到场通知",
    "把集合时间、展厅位置和入场方式写在一起。",
  ],
  [
    "mobile-agenda",
    5,
    "排好开幕当天的日程",
    "9 点检查展厅，10 点开幕。点开活动查看详情。",
  ],
  [
    "mobile-agenda-details",
    5,
    "出发前，再看一眼",
    "地点在一层东展厅，10 点致辞，10:30 开始导览。",
  ],
];

const translations = {
  "en-US": [
    ["Ask Aithru", "Ask when the exhibition opens."],
    [
      "One workspace\nFive apps",
      "Open Drive for plans or Docs to finish yesterday’s notice.",
    ],
    ["Keep files\ntogether", "Store plans, notes and schedules in Drive."],
    [
      "Check the date",
      "Compare file sizes and edit dates before sending the plan.",
    ],
    ["Search by\nquestion", "Find the opening time in the meeting notes."],
    ["Check the\nsource", "Read the notes. Doors open at 10, tours at 10:30."],
    ["Draft a report", "Turn two sets of notes into a weekly update."],
    ["Write a notice", "Share arrival time and entrance details."],
    ["Plan the day", "Check the hall at 9 before opening at 10."],
    ["Check details", "April 18 at 10 am in the East Hall."],
  ],
  "ja-JP": [
    ["AI に質問", "春の展覧会の開幕日を聞いてみます。"],
    ["5 つのアプリ", "図面の確認や文書作成をここから始めます。"],
    ["資料を一か所に", "議事録、図面、進行表を保存します。"],
    ["更新日を確認", "図面を送る前に最新のファイルを確認します。"],
    ["質問で検索", "開幕時刻を議事録と進行表から探します。"],
    ["原文で確認", "10 時に開幕、10 時半にガイド開始です。"],
    ["週報の作成", "2 つの議事録から進捗と分担をまとめます。"],
    ["案内を書く", "集合時間、入口、入館証の受取場所を共有します。"],
    ["当日の予定", "9 時に会場を確認し、10 時に開幕します。"],
    ["詳細を確認", "4 月 18 日午前 10 時、1 階東展示室です。"],
  ],
};
const copy = translations[document.documentElement.lang];
if (copy) {
  desktop.forEach((row, i) => row.splice(2, 2, ...copy[i]));
  mobile.forEach((row, i) =>
    row.splice(
      2,
      2,
      ...copy[[0, 2, 4, 5, 6, 7, 8, 9][i]].map((s) => s.replace("\n", " ")),
    ),
  );
}
