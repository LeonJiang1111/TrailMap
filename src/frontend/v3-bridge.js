// Wails v3 桥接层：把 v3 生成的服务绑定注入成 v2 风格的全局对象，
// 让原有前端代码（window.go.main.App.* / window.runtime.OnFileDrop）无需改动。
//
// 加载顺序：本模块 → 注入 window.go/window.runtime → 以经典脚本方式加载 app.js
// （app.js 顶层函数需要保持为全局，不能用 import 方式执行）。

import { Events } from "/wails/runtime.js";
import { App } from "./bindings/trail_map/index.js";

window.go = window.go || {};
window.go.main = window.go.main || {};
window.go.main.App = App;

// 文件拖放：v3 由 Go 窗口的 WindowFilesDropped 事件转发为 "trail:file-drop"，
// 这里适配成 v2 的 OnFileDrop(callback) 形式（callback(x, y, paths)）。
const fileDropCallbacks = [];
window.runtime = window.runtime || {};
window.runtime.OnFileDrop = function (callback) {
  if (typeof callback === "function") fileDropCallbacks.push(callback);
  return () => {
    const i = fileDropCallbacks.indexOf(callback);
    if (i >= 0) fileDropCallbacks.splice(i, 1);
  };
};

// v3 的 Events.On 回调收到的是 WailsEvent 对象（{ name, data, sender? }），
// 不是数据本身——必须取 event.data，否则 files 永远为空、拖放静默失效。
Events.On("trail:file-drop", (event) => {
  const payload = (event && event.data) || {};
  const files = Array.isArray(payload.files) ? payload.files : [];
  if (!files.length) return;
  const x = Number(payload.x) || 0;
  const y = Number(payload.y) || 0;
  for (const cb of fileDropCallbacks) {
    try {
      cb(x, y, files, true);
    } catch (err) {
      console.error("file drop handler failed:", err);
    }
  }
});

// v3 只把拖放派发给带 data-file-drop-target 的元素；整页作为拖放目标，
// 具体落点（侧栏/地图）仍由 app.js 的坐标判断。
document.body.setAttribute("data-file-drop-target", "");

// 以经典脚本加载 app.js，保持其全局函数/变量语义与 v2 一致
const script = document.createElement("script");
script.src = "./app.js";
script.async = false;
document.body.appendChild(script);
