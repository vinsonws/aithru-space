import { translate } from "./language.js";

// A single order for both layouts. Two desktop views have no phone capture.
export const desktop = [
  ["platform", "mobile-platform", "工作台", "提问"],
  ["directory", null, "工作台", "应用目录"],
  ["drive", "mobile-drive", "云盘", "网格"],
  ["drive-list", null, "云盘", "列表"],
  ["knowledge-list", "mobile-knowledge", "知识", "搜索"],
  ["knowledge", "mobile-knowledge-reader", "知识", "正文"],
  ["agent", "mobile-agent", "智能体", "筹展周报"],
  ["write", "mobile-write", "文页", "开幕通知"],
  ["agenda", "mobile-agenda", "日程", "时间表"],
  ["agenda-details", "mobile-agenda-details", "日程", "详情"],
].map(([key, phone, app, caption]) => ({
  key,
  phone,
  app,
  title: translate(app) + " · " + translate(caption),
}));
export const mobile = desktop.filter((shot) => shot.phone);

// Clickable regions in the original viewport: x, y, width, height, destination.
const apps = ["drive", "knowledge-list", "agent", "write", "agenda"];
export const targets = {
  platform: [
    [472, 631, 210, 105, "directory"],
    ...apps.map((to, i) => [155 + 60 * i, 0, 60, 47, to]),
  ],
  directory: apps.map((to, i) => [
    13 + (i % 3) * 375,
    151 + Math.floor(i / 3) * 182,
    357,
    167,
    to,
  ]),
  drive: [[815, 0, 40, 64, "drive-list"]],
  "drive-list": [[777, 0, 40, 64, "drive"]],
  "knowledge-list": [[287, 298, 838, 176, "knowledge"]],
  knowledge: [[1055, 300, 63, 67, "knowledge-list"]],
  agenda: [[925, 314, 130, 157, "agenda-details"]],
  "agenda-details": [
    [0, 0, 425, 740, "agenda"],
    [927, 0, 224, 740, "agenda"],
  ],
  "mobile-knowledge": [[255, 585, 130, 65, "knowledge"]],
  "mobile-knowledge-reader": [[296, 434, 85, 83, "knowledge-list"]],
  "mobile-agenda": [[55, 282, 310, 130, "agenda-details"]],
  "mobile-agenda-details": [[0, 0, 390, 650, "agenda"]],
};
