/* global maplibregl */
'use strict';

// ---------- 常量 ----------
const FALLBACK_STYLE = {
  version: 8,
  name: 'fallback',
  sources: {},
  layers: [{ id: 'background', type: 'background', paint: { 'background-color': '#eef1f4' } }],
};
const CENTER = [114.074476, 22.791416];
const PALETTE = ['#ff5722', '#1e88e5', '#43a047', '#8e24aa', '#fb8c00',
  '#00acc1', '#d81b60', '#7cb342', '#5e35b1', '#c0ca33'];

// 点位属性 type（v0.25.0）：与 icons/SDF/ 图标文件名一一对应，顺序同设计稿。
// zh = 界面上显示的中文名，t = GPX <type> 规范的英文取值（全小写）。
const POINT_TYPES = [
  { t: 'start', zh: '起点', en: 'Start' },
  { t: 'finish', zh: '终点', en: 'Finish' },
  { t: 'checkpoint', zh: 'CP点', en: 'Checkpoint' },
  { t: 'timing', zh: '计时点', en: 'Timing' },
  { t: 'aid', zh: '补给点', en: 'Aid' },
  { t: 'water', zh: '水站', en: 'Water' },
  { t: 'medical', zh: '医疗', en: 'Medical' },
  { t: 'rescue', zh: '救援点', en: 'Rescue' },
  { t: 'guide', zh: '指引牌', en: 'Guide' },
  { t: 'marshal', zh: '指引员', en: 'Marshal' },
  { t: 'hazard', zh: '危险点', en: 'Hazard' },
  { t: 'alert', zh: '警示点', en: 'Alert' },
  { t: 'cutoff', zh: '关门点', en: 'Cutoff' },
  { t: 'exit', zh: '撤退点', en: 'Exit' },
  { t: 'parking', zh: '停车点', en: 'Parking' },
  { t: 'transport', zh: '接驳/交通', en: 'Transport' },
  { t: 'camp', zh: '营地', en: 'Camp' },
  { t: 'dropbag', zh: '换装包', en: 'Dropbag' },
  { t: 'viewpoint', zh: '观景点', en: 'Viewpoint' },
  { t: 'summit', zh: '山顶', en: 'Summit' },
  { t: 'crossing', zh: '涉水点', en: 'Crossing' },
  { t: 'toilet', zh: '厕所', en: 'Toilet' },
  { t: 'rest', zh: '休息点', en: 'Rest' },
  { t: 'photo', zh: '摄影点', en: 'Photo' },
  { t: 'hotel', zh: '住宿', en: 'Hotel' },
];
// 默认勾选（与 Go 端 config.DefaultPointTypes 一致）
const DEFAULT_POINT_TYPES = ['start', 'finish', 'checkpoint', 'aid', 'guide',
  'marshal', 'hazard', 'alert', 'rescue', 'toilet'];

// 设置面板图标的着色（v0.26.0）：按语义分组固定配色，跨会话/版本一致，不随机。
// 只用于设置对话框里的图标预览；地图上的图标颜色仍由「标记点位」前的线路色块决定。
const POINT_TYPE_COLORS = {
  start: '#2e9e5b', finish: '#d64545',
  checkpoint: '#2f7de1', timing: '#1aa3b8', cutoff: '#8e5bd0',
  aid: '#e8862a', water: '#3aa9e0', dropbag: '#c9a227', rest: '#e8862a', camp: '#c9a227',
  rescue: '#c62828', medical: '#e0536f', toilet: '#607d8b',
  guide: '#2aa198', marshal: '#7cb342', parking: '#4c6ef5', transport: '#4c6ef5', exit: '#2aa198',
  hazard: '#e64a19', alert: '#b71c1c', crossing: '#37474f',
  viewpoint: '#7b4bc4', summit: '#8d6e63', photo: '#78909c', hotel: '#8d6e63',
};
function pointTypeColor(t) {
  return POINT_TYPE_COLORS[t] || '#2f7de1';
}

function pointTypeDef(t) {
  return POINT_TYPES.find(p => p.t === t) || null;
}
function pointTypeLabel(t) {
  const d = pointTypeDef(t);
  return d ? `${d.zh}（${d.en}）` : t;
}
// 当前生效的点位类型清单（来自设置勾选；缺失=默认 10 个，空数组=一个都不启用）
function enabledPointTypes() {
  const arr = appConfig && appConfig.points && appConfig.points.enabledTypes;
  if (!Array.isArray(arr)) return DEFAULT_POINT_TYPES.slice();
  return arr.filter(t => pointTypeDef(t));
}

const statusEl = document.getElementById('status');
const mapSelect = document.getElementById('map-select');
const trackListEl = document.getElementById('track-list');
const trackEmptyEl = document.getElementById('track-empty');

let mapsList = [];        // [{id, name, description}]，仅来自 ListMaps() 扫描结果
let tileBase = '';        // 本地瓦片服务 base URL（GetConfig 返回），空串 = 相对路径
let currentMapId = '';    // 当前底图 id，空串 = 空白兜底
let basemapBroken = false;

// 轨迹条目集合：[{id, name, color, fc, visible}]，同名重复加载视为独立条目
let entries = [];
let nextEntryId = 1;
let appDefaults = null;   // GetConfig().defaults：默认底图/导出/UI/视图记忆
let cfgFirstRun = false;  // 首次启动（新建配置）
let cfgLastMap = '';      // 上次使用的底图

function styleURL(id) {
  return `${tileBase}/styles/${encodeURIComponent(id)}.json`;
}

// ---------- 状态栏 ----------
function setStatus(msg, cls) {
  statusEl.textContent = msg;
  statusEl.className = 'status' + (cls ? ' ' + cls : '');
}

// 界面异常不再静默：统一打到控制台（不打扰用户的界面）
window.addEventListener('error', (e) => {
  if (window.console && console.error) console.error('[ui]', e && (e.message || e.error));
});
window.addEventListener('unhandledrejection', (e) => {
  if (window.console && console.error) console.error('[ui] promise', e && e.reason);
});

function refreshStatus(extra) {
  let pts = 0, lines = 0, km = 0;
  for (const e of entries) {
    const s = entryStats(e.fc);
    // 点位只统计渲染点位的条目（线段子项内部保留的点位不重复计数）
    if (e.renderPoints) pts += s.pts;
    lines += s.lines; km += s.km;
  }
  const cur = mapsList.find(m => m.id === currentMapId);
  const baseName = basemapBroken ? '空白（底图不可用）' : (cur ? cur.name : '空白');
  let msg = `条目 ${entries.length} · 点位 ${pts} · 轨迹 ${lines} · 总里程 ${km.toFixed(1)} km · 底图：${baseName}`;
  if (extra) msg += ' · ' + extra;
  setStatus(msg, basemapBroken ? 'warn' : 'ok');
}

// ---------- 纯函数：里程与标记 ----------

// haversine 距离（公里）
function haversineKm(a, b) {
  const R = 6371.0088, rad = Math.PI / 180;
  const dLat = (b[1] - a[1]) * rad, dLon = (b[0] - a[0]) * rad;
  const s = Math.sin(dLat / 2) ** 2 +
    Math.cos(a[1] * rad) * Math.cos(b[1] * rad) * Math.sin(dLon / 2) ** 2;
  return 2 * R * Math.asin(Math.sqrt(s));
}

function lineLengthKm(coords) {
  let sum = 0;
  for (let i = 1; i < coords.length; i++) sum += haversineKm(coords[i - 1], coords[i]);
  return sum;
}

// 沿线距离 d（km）处的插值坐标；d 超出末端时返回终点
function pointAtDistance(coords, d) {
  let acc = 0;
  for (let i = 1; i < coords.length; i++) {
    const seg = haversineKm(coords[i - 1], coords[i]);
    if (acc + seg >= d && seg > 0) {
      const t = (d - acc) / seg;
      const a = coords[i - 1], b = coords[i];
      return [a[0] + (b[0] - a[0]) * t, a[1] + (b[1] - a[1]) * t];
    }
    acc += seg;
  }
  return coords[coords.length - 1];
}

// 沿一条 LineString 按间隔生成里程标记：[{coord, km}]
// 从起点 0 起每累积 intervalKm 放一个（k=1..floor(total/interval)）
function markersForLine(coords, intervalKm) {
  const total = lineLengthKm(coords);
  const out = [];
  for (let k = 1; k * intervalKm <= total + 1e-9; k++) {
    out.push({ coord: pointAtDistance(coords, k * intervalKm), km: k * intervalKm });
  }
  return out;
}

// 标签文字：0.1 间隔 → "0.1km"，其余整数公里 → "5km"
function formatKmLabel(v) {
  const r = Math.round(v * 10) / 10;
  return (Number.isInteger(r) ? String(r) : r.toFixed(1)) + 'km';
}

// 汇总所有可见条目的里程标记为 FeatureCollection
// 间隔按条目样式单独设置（v0.34.0，e.style.mileageInterval，0=不显示；原顶栏全局开关已移除）
// m：目标地图（重叠偏移生效时按切线屏幕法线把标记平移到偏移后的线上）
function buildMarkersFC(m) {
  const fc = { type: 'FeatureCollection', features: [] };
  const offs = offsetsFor(m);
  for (const e of entries) {
    if (!e.visible) continue;
    const intervalKm = (e.style && e.style.mileageInterval) || 0;
    if (intervalKm <= 0) continue;
    const off = offs.get(e.id) || 0;
    for (const f of e.fc.features) {
      const g = f.geometry || {};
      const lines = g.type === 'LineString' ? [g.coordinates]
        : g.type === 'MultiLineString' ? g.coordinates : [];
      for (const coords of lines) {
        for (const mk of markersForLine(coords, intervalKm)) {
          let c = mk.coord;
          if (off !== 0 && m) {
            // 与线路几何一致：屏幕水平整体平移（viewport 语义），不再按局部法线
            const p = m.project(c);
            const ll = m.unproject([p.x + off, p.y]);
            c = [ll.lng, ll.lat];
          }
          fc.features.push({
            type: 'Feature',
            geometry: { type: 'Point', coordinates: c },
            properties: Object.assign({ label: formatKmLabel(mk.km) }, entryStyleProps(e)),
          });
        }
      }
    }
  }
  return fc;
}

// 条目统计：点数/线段数/里程
function entryStats(fc) {
  let pts = 0, lines = 0, km = 0;
  for (const f of fc.features) {
    const g = f.geometry || {};
    if (g.type === 'Point') pts++;
    else if (g.type === 'MultiPoint') pts += g.coordinates.length;
    else if (g.type === 'LineString') { lines++; km += lineLengthKm(g.coordinates); }
    else if (g.type === 'MultiLineString') { lines += g.coordinates.length; for (const c of g.coordinates) km += lineLengthKm(c); }
  }
  return { pts, lines, km };
}

// ---------- 条目管理 ----------
// 条目样式默认值（恢复默认时回到此值；color 回调到调色板分配色）
const STYLE_DEFAULTS = { labelColor: null, markerColor: null, lineWidth: 3, lineOpacity: 1, labelSize: 12, markerSize: 10, iconDefaultColor: false, lineStyle: 'solid', mileageInterval: 0 };

function defaultStyle(paletteColor) {
  return {
    color: paletteColor,
    labelColor: paletteColor,
    markerColor: paletteColor,
    lineWidth: STYLE_DEFAULTS.lineWidth,
    lineOpacity: STYLE_DEFAULTS.lineOpacity,
    labelSize: STYLE_DEFAULTS.labelSize,
    markerSize: STYLE_DEFAULTS.markerSize,
    iconDefaultColor: STYLE_DEFAULTS.iconDefaultColor, // 图标使用默认色（v0.29.0）：图标固定为各类型默认色，不随点位颜色
    lineStyle: STYLE_DEFAULTS.lineStyle, // 线段显示风格（v0.32.0）：solid 实线 / dashed 虚线 / points 只显示定位点 / arrows 实线带方向箭头 / dasharrows 虚线带方向箭头
    mileageInterval: STYLE_DEFAULTS.mileageInterval, // 里程标记间隔 km（v0.34.0 每条线段单独设置），0=不显示
  };
}

function addEntry(name, fc, fitTo, opts) {
  // baseColor：单轨迹的标记点位子项默认与线段同色（加载后改线色不联动）
  const color = (opts && opts.baseColor) || PALETTE[(nextEntryId - 1) % PALETTE.length];
  const entry = {
    id: nextEntryId++,
    name,
    color, // 调色板分配色（恢复默认用），实际渲染色为 style.color
    style: defaultStyle(color),
    fc: fc && fc.type === 'FeatureCollection' ? fc : { type: 'FeatureCollection', features: [] },
    visible: true,
    renderPoints: !(opts && opts.renderPoints === false), // 轨迹拆分条目内部保留点位但不渲染
    groupId: opts && opts.groupId || null,   // v1.3.0 文件分组
    childKey: opts && opts.childKey || null, // 组内稳定子线标识（图钉配置持久化用）
    isMarker: !!(opts && opts.isMarker),     // 标记点位子线（无色块/收藏）
  };
  entries.push(entry);
  // 分析剖面（重采样+滤波）按生效场景计算
  ensureProfile(entry);
  // 本地高程开关开启时，新条目自动采样（异步，完成后刷新视图）
  if (useDemEle && window.go && window.go.main && window.go.main.App) {
    sampleEntryElevations(entry).then((missed) => {
      refreshEleViews();
      if (missed > 0) {
        setStatus(`${missed} 个点超出 DEM 覆盖范围，已用原始高程`, 'warn');
      }
    }).catch(() => {});
  }
  refreshData(map);
  renderSidebar();
  refreshStatus();
  refreshExportEstimateIfOpen();
  if (fitTo) fitToData();
  return entry;
}

// ---------- 文件分组（v1.3.0）：所有加载文件统一两层结构 ----------
// group：主文件行（组三态 checkbox/展开折叠/原始文件名/📌图钉/☆文件收藏）
// child：子线（独立 checkbox/色块样式/线段名/×删除/点击选中详情）
let nextGroupId = 1;
let groups = []; // {id, name, sourcePath, identity, sourceFavorite, favoritePath, pinned, pinCache, collapsed, childIds: []}

function groupEntries(g) {
  return g.childIds.map(id => entries.find(e => e.id === id)).filter(Boolean);
}

function orderedEntries() {
  const out = [];
  const seen = new Set();
  for (const g of groups) {
    for (const e of groupEntries(g)) {
      out.push(e);
      seen.add(e.id);
    }
  }
  for (const e of entries) if (!seen.has(e.id)) out.push(e);
  return out;
}

function deriveSingleLinePointAttribution(fc, lf, fallbackName) {
  const tn = (lf.properties && String(lf.properties.name || '').trim()) || String(fallbackName || '').trim();
  if (!tn) return;
  const coords = lf.geometry.type === 'LineString' ? [lf.geometry.coordinates] : lf.geometry.coordinates;
  const dummyEntry = { fc };
  for (const f of fc.features) {
    const g = f.geometry || {};
    if (g.type !== 'Point') continue;
    f.properties = f.properties || {};
    if (f.properties.tracks !== undefined) continue; // 已带归属（含显式空数组 tracks:[]）
    if (projectPointToTrack(dummyEntry, g.coordinates, coords).offM <= 50) {
      f.properties.tracks = [tn];
    }
  }
}

// 与 addFileEntries 同口径拆分（多轨迹 N+1），但建成 group。
// opts: {sourcePath, identity, sourceFavorite, pinCache}
function addFileGroup(name, fc, opts) {
  opts = opts || {};
  if (!fc || fc.type !== 'FeatureCollection') return null;
  const lineFeats = [];
  const sharedFeats = []; // Point / Polygon / MultiPoint / MultiPolygon 等
  for (const f of fc.features) {
    const t = (f.geometry || {}).type;
    if (t === 'LineString' || t === 'MultiLineString') lineFeats.push(f);
    else sharedFeats.push(f);
  }
  const group = {
    id: 'g' + (nextGroupId++),
    name,
    sourcePath: opts.sourcePath || null,
    identity: opts.identity || opts.sourcePath || null,
    sourceFavorite: opts.sourceFavorite || null,
    favoritePath: null,
    pinned: false,
    pinCache: opts.pinCache || null,
    collapsed: false,
    childIds: [],
  };
  const children = [];
  const mkChild = (childName, childFC, childKey, isMarker, renderPoints, baseColor) => {
    const e = addEntry(childName, childFC, false,
      { renderPoints, groupId: group.id, childKey, isMarker, baseColor });
    group.childIds.push(e.id);
    children.push(e);
    return e;
  };
  // 归属自动推导（v1.15.0 规则）：仅单线段文件——无归属信息的点位按 50m 规则推导
  // 是否归属该线段（在 50m 内写 tracks=[线段名]，不在则不写=共享）；
  // 线段未命名时回退文件名，与 entryTrackName 的读取口径一致；
  // 多线段文件严格按文件 type/ExtendedData 解析，不做任何推导（无标记=共享，保持缺失）。
  // tracks 已存在（含显式空数组）不推导；会话覆盖层恢复后也只补全缺失 tracks 的旧缓存点位。
  if (lineFeats.length === 1) {
    deriveSingleLinePointAttribution(fc, lineFeats[0], name);
  }
  // v1.6.0：所有文件的线段子项一律不直接渲染点位（内部保留点位供详情/分析）；
  // 只要有点/面即另建「标记点位」子项（无点位不建）。单轨迹 1+1，多轨迹 N+1。
  const lineChildren = [];
  if (lineFeats.length === 1) {
    // 单线路：主文件下一个线段子线（名称取轨迹名，无则回退；fc 保留全部点位供分析）
    const lk = (lineFeats[0].properties &&
      String(lineFeats[0].properties.name || '').trim()) || '__line';
    lineChildren.push(mkChild(name, fc, lk, false, false));
  } else if (lineFeats.length > 1) {
    lineFeats.forEach((lf, i) => {
      const trkName = (lf.properties && String(lf.properties.name || '').trim()) || `轨迹${i + 1}`;
      // 轨迹子线内部保留全部点位（供详情/分析），但地图上不渲染点位
      const entryFC = JSON.parse(JSON.stringify({
        type: 'FeatureCollection',
        features: sharedFeats.concat([lf]),
      }));
      lineChildren.push(mkChild(`${name}:${trkName}`, entryFC, 'trk:' + trkName, false, false));
    });
  }
  // 全部点位/面单独成「标记点位」子线（只渲染它们，样式独立于线段）
  if (sharedFeats.length > 0) {
    const ptsFC = JSON.parse(JSON.stringify({ type: 'FeatureCollection', features: sharedFeats }));
    // 单轨迹时标记点位默认与线段同色（加载后改线色不自动联动）；
    // 多轨迹沿用独立调色板色。纯点位/面文件沿用旧 childKey '__line' 保持图钉兼容。
    const single = lineChildren.length === 1 && lineFeats.length === 1;
    const markerKey = lineFeats.length === 0 ? '__line' : '__markers';
    mkChild(`${name}:标记点位`, ptsFC, markerKey, true, true,
      single ? lineChildren[0].color : null);
  }
  groups.push(group);
  return { group, children };
}

// 兼容包装（测试注入等旧调用）：建组并返回子线数组
function addFileEntries(name, fc, fitTo) {
  const r = addFileGroup(name, fc, {});
  if (fitTo) fitToData();
  return r ? r.children : [];
}

// 侧栏操作影响导出范围，面板打开时同步重估
function refreshExportEstimateIfOpen() {
  if (!exportPanel.hidden) updateExportEstimate();
}

function removeEntry(id) {
  entries = entries.filter(e => e.id !== id);
  selectedIds = selectedIds.filter(x => x !== id);
  // 子行删除从组内移除并同步缓存；空组一并移除（含会话缓存）
  const g = groups.find(x => x.childIds.includes(id));
  if (g) {
    g.childIds = g.childIds.filter(x => x !== id);
    if (g.childIds.length === 0) {
      groups = groups.filter(x => x.id !== g.id);
      removeSessionGroup(g);
    } else {
      syncSessionGroup(g);
    }
  }
  refreshData(map);
  renderSidebar();
  renderInfoPanels();
  refreshStatus();
  refreshExportEstimateIfOpen();
}

function setEntryVisible(id, visible) {
  const e = entries.find(x => x.id === id);
  if (!e) return;
  e.visible = visible;
  // 组已缓存时同步子线显示配置（异步，失败状态提示）
  const g = groups.find(x => x.id === e.groupId);
  if (g) syncSessionGroup(g);
  refreshData(map);
  renderSidebar();
  refreshExportEstimateIfOpen();
}

function clearEntries() {
  entries = [];
  groups = [];
  selectedIds = [];
  refreshData(map);
  renderSidebar();
  renderInfoPanels();
  refreshStatus();
  refreshExportEstimateIfOpen();
}

// 「清除线路」（v1.11.0）：清除全部未图钉的 group（含会话缓存），图钉组保留
function clearUnpinnedGroups() {
  const doomed = groups.filter(g => !g.pinned);
  for (const g of doomed) {
    for (const eid of g.childIds) {
      entries = entries.filter(e => e.id !== eid);
      selectedIds = selectedIds.filter(x => x !== eid);
    }
    groups = groups.filter(x => x.id !== g.id);
    removeSessionGroup(g);
  }
  refreshData(map);
  renderSidebar();
  renderInfoPanels();
  refreshStatus();
  refreshExportEstimateIfOpen();
  if (doomed.length) {
    setStatus(`已清除 ${doomed.length} 个未图钉文件（图钉组保留）`, 'ok');
  } else {
    setStatus('没有可清除的未图钉线路', 'ok');
  }
}

function visibleIds() {
  return entries.filter(e => e.visible).map(e => e.id);
}

// 合并全部条目为一个 FeatureCollection，feature 携带条目样式属性（数据驱动渲染）
// displayOffset：线路重叠偏移（屏幕 px，随 zoom/参数重算；不改原始数据，
// 渲染几何在 buildTracksFC 中按屏幕水平整体预平移——line-translate 不支持 data-driven）
function entryStyleProps(e, m, renderOrder) {
  return {
    entryId: e.id,
    renderOrder: renderOrder === undefined ? 0 : renderOrder,
    entryColor: e.style.color,
    lineWidth: e.style.lineWidth,
    lineOpacity: e.style.lineOpacity,
    lineStyle: e.style.lineStyle || 'solid',
    labelColor: e.style.labelColor,
    labelSize: e.style.labelSize,
    markerColor: e.style.markerColor,
    markerSize: e.style.markerSize,
    displayOffset: offsetsFor(m).get(e.id) || 0,
  };
}

// 显示几何整体水平平移（viewport 语义：屏幕 x + offsetPx；原始 fc 不动）
function translateCoordsScreen(m, coords, offsetPx) {
  if (!offsetPx) return coords;
  return coords.map(c => {
    const p = m.project([c[0], c[1]]);
    const ll = m.unproject([p.x + offsetPx, p.y]);
    return c.length > 2 ? [ll.lng, ll.lat, c[2]] : [ll.lng, ll.lat];
  });
}

// 线路几何按条目偏移预平移（LineString/MultiLineString；点位/面不动）
function translatedGeom(m, g, off) {
  if (!off || !g) return g;
  if (g.type === 'LineString') {
    return { type: 'LineString', coordinates: translateCoordsScreen(m, g.coordinates, off) };
  }
  if (g.type === 'MultiLineString') {
    return { type: 'MultiLineString', coordinates: g.coordinates.map(c => translateCoordsScreen(m, c, off)) };
  }
  // 「只显示定位点」风格的顶点 MultiPoint 同样随线路偏移
  if (g.type === 'MultiPoint') {
    return { type: 'MultiPoint', coordinates: translateCoordsScreen(m, g.coordinates, off) };
  }
  return g;
}

// ---------- 点位照片缩略图（v1.9.0） ----------
// 注册表：photoPath → {iconId, img, pending}；icon-image data-driven 按 photoIcon 属性渲染。
// 方案 A：properties.photo 只存绝对路径引用，文件失效/解码失败回退普通圆点，HEIC 用通用 📷 图标。
const photoIcons = new Map();
const HEIC_ICON_ID = 'photo-heic';
let photoIconSeq = 1;

function photoPathOf(f) {
  const p = f && f.properties && f.properties.photo;
  return (typeof p === 'string' && p) ? p : null;
}
function isHeicPath(p) { return /\.heic$/i.test(p); }

// 当前需要缩略图的路径集合：可见且渲染点位的条目、未被逐点 hidden 的点
function neededPhotoPaths() {
  const set = new Set();
  for (const e of entries) {
    if (!e.visible || !e.renderPoints) continue;
    for (const f of e.fc.features) {
      const g = f.geometry || {};
      if (g.type !== 'Point' && g.type !== 'MultiPoint') continue;
      if (f.properties && f.properties.hidden) continue;
      const p = photoPathOf(f);
      if (p) set.add(p);
    }
  }
  return set;
}

function ensureHeicIcon(m) {
  if (m.hasImage(HEIC_ICON_ID)) return;
  const cv = document.createElement('canvas');
  cv.width = cv.height = 48;
  const ctx = cv.getContext('2d');
  ctx.font = '34px sans-serif';
  ctx.textAlign = 'center';
  ctx.textBaseline = 'middle';
  ctx.fillText('📷', 24, 27);
  // canvas 直接传 addImage 在 MapLibre v5 会校验失败（mismatched image size），传 ImageData
  try { m.addImage(HEIC_ICON_ID, ctx.getImageData(0, 0, 48, 48)); } catch (_) { /* 样式未就绪时下一轮重试 */ }
}

// 参与的地图实例（主地图 + 导出离屏地图，如果已创建）
function photoMaps() {
  const ms = [map];
  if (window.__exportMap) ms.push(window.__exportMap);
  return ms;
}

// 同步缩略图注册：缺失的异步取 Go 缩略图注册进各地图，不再需要的清理 removeImage
function syncPhotoIcons(m) {
  const needed = neededPhotoPaths();
  let needHeic = false;
  for (const p of needed) if (isHeicPath(p)) needHeic = true;
  if (!photoThumbsEnabled && needed.size > 0) needHeic = true; // 关闭缩略图：统一 📷
  if (pointIconStyleEnabled && needed.size > 0) needHeic = true; // 图标样式：照片降级为 📷 小徽标
  if (needHeic) ensureHeicIcon(m);
  for (const p of needed) {
    if (isHeicPath(p)) continue;
    let rec = photoIcons.get(p);
    if (!rec) {
      if (!window.go || !window.go.main || !window.go.main.App || !window.go.main.App.PhotoThumb) continue;
      rec = { iconId: 'ph-' + (photoIconSeq++), img: null, pending: true };
      photoIcons.set(p, rec);
      window.go.main.App.PhotoThumb(p).then(url => {
        const img = new Image();
        img.onload = () => {
          rec.img = img;
          rec.pending = false;
          for (const mm of photoMaps()) {
            if (!mm.hasImage(rec.iconId)) {
              try { mm.addImage(rec.iconId, rec.img); } catch (_) { /* 下一轮重试 */ }
            }
          }
          // photoIcon 属性生效，重绘出缩略图（样式未就绪时等 styledata 统一刷新）
          if (map.isStyleLoaded && map.isStyleLoaded()) refreshData(map);
        };
        img.onerror = () => photoIcons.delete(p);
        img.src = url;
      }).catch(() => {
        photoIcons.delete(p); // 文件失效/解码失败：回退普通圆点
        refreshData(map);
      });
      continue;
    }
    if (rec.img && !m.hasImage(rec.iconId)) {
      try { m.addImage(rec.iconId, rec.img); } catch (_) { /* 样式未就绪时下一轮重试 */ }
    }
  }
  // 清理不再需要的注册（数据刷新/条目删除不泄漏）
  for (const [p, rec] of [...photoIcons]) {
    if (needed.has(p)) continue;
    for (const mm of photoMaps()) {
      if (mm.hasImage(rec.iconId)) mm.removeImage(rec.iconId);
    }
    photoIcons.delete(p);
  }
}

// 照片缩略图开关（v1.16.0 设置项）：关闭时有照片的点位统一显示 📷 图标（点击查看照常）
let photoThumbsEnabled = true;

// ---------- 点位类型图标（v0.26.0） ----------
// 开关来自设置 [points] icon_style（默认关闭 = 沿用彩色圆点）。
// 图标素材是真 SDF（icons/SDF，alpha=距离场，字形是水滴内部的半透明谷）。
// 运行时用 canvas 合成「彩色水滴 + 纯白字形」：原图按点位颜色整体着色（source-atop）
// → destination-over 垫白 → destination-in 剪影（icons/sil）裁掉外部白色
// → source-over 字形遮罩（icons/glyph）把字形刷成纯白，按 (类型, 颜色) 组合缓存注册。
let pointIconStyleEnabled = false;
// 图标大小倍率（0.5–2.0，1.0=原始 34px 高）与透明度（0.1–1.0），设置弹窗保存即生效（v0.31.0）
let ptypeIconSize = 1;
let ptypeIconOpacity = 1;
const PTYPE_ICON_H = 34;
const DEFAULT_PTYPE_ICON = 'default'; // 无属性点位的兜底图标（不在「点位属性(type)」中，不可勾选）
const ptypeIconCache = new Map(); // type → {img, sil, glyph, failed}

// 并载入一个类型的三份位图：SDF 原图 + 剪影 + 字形遮罩；原图失败标记 failed（回退圆点），
// 剪影/遮罩缺失时回退旧的透明字形渲染
function loadPtypeImages(t, rec, done) {
  let pending = 3;
  const finish = () => { if (--pending === 0 && done) done(); };
  const load = (key, src, required) => {
    const img = new Image();
    img.onload = () => { rec[key] = img; finish(); };
    img.onerror = () => { if (required) rec.failed = true; finish(); };
    img.src = src;
  };
  load('img', 'icons/' + t + '.png', true);
  load('sil', 'icons/sil/' + t + '.png', false);
  load('glyph', 'icons/glyph/' + t + '.png', false);
}
const ptypeTintCache = new Set(); // 已注册过的 "地图id|图标id" 组合，避免重复 addImage

function ptypeColorKey(c) { return String(c || '#ff5722').replace('#', '').toLowerCase(); }
function ptypeTintedId(t, color) { return 'pt-' + t + '-' + ptypeColorKey(color); }

// 参与玩家：主地图 + 导出离屏地图
function ptypeMaps() { return photoMaps(); }

// 需要图标的 (type, color) 组合：可见条目里的可见点位。
// 没有有效 type 的点位统一用默认图标（icons/default.png，颜色同样取点位颜色 labelColor）。
// 条目勾选「图标使用默认色」时，图标颜色固定为该类型的默认色（POINT_TYPE_COLORS，
// 即设置网格里的配色；无属性的默认图标取兜底色，与设置预览一致），不随点位颜色变化。
function ptypeIconColor(e, t) {
  if (e.style && e.style.iconDefaultColor) return pointTypeColor(t);
  return (e.style && (e.style.labelColor || e.style.color)) || '#ff5722';
}

function neededPtypePairs() {
  const out = new Map();
  for (const e of entries) {
    if (!e.visible || !e.renderPoints) continue;
    for (const f of e.fc.features) {
      const g = f.geometry || {};
      if (g.type !== 'Point' && g.type !== 'MultiPoint') continue;
      if (f.properties && f.properties.hidden) continue;
      const raw = f.properties && f.properties.type;
      const t = (typeof raw === 'string' && pointTypeDef(raw)) ? raw : DEFAULT_PTYPE_ICON;
      const color = ptypeIconColor(e, t);
      out.set(t + '|' + color, [t, color]);
    }
  }
  return [...out.values()];
}

// 着色并注册：SDF 原图整片染成点位颜色；剪影/遮罩就绪时合成纯白字形
// （垫白 + 剪影裁剪 + 字形遮罩），否则保持旧的透明字形渲染
function registerPtypeIcon(m, t, rec, color) {
  const id = ptypeTintedId(t, color);
  const mapKey = (m.__ptypeKey = m.__ptypeKey || ('m' + Math.random().toString(36).slice(2, 7)));
  if (m.hasImage(id)) return true;
  try {
    const img = rec.img;
    const h = PTYPE_ICON_H;
    const w = Math.max(1, Math.round(img.naturalWidth * h / Math.max(1, img.naturalHeight)));
    const cv = document.createElement('canvas');
    cv.width = w; cv.height = h;
    const ctx = cv.getContext('2d');
    ctx.drawImage(img, 0, 0, w, h);
    ctx.globalCompositeOperation = 'source-atop';
    ctx.fillStyle = color || '#ff5722';
    ctx.fillRect(0, 0, w, h);
    if (rec.sil && rec.glyph) {
      // 彩色水滴 + 纯白字形：镂空谷垫白 → 剪影裁掉外部白色 → 字形核心刷纯白
      ctx.globalCompositeOperation = 'destination-over';
      ctx.fillStyle = '#ffffff';
      ctx.fillRect(0, 0, w, h);
      ctx.globalCompositeOperation = 'destination-in';
      ctx.drawImage(rec.sil, 0, 0, w, h);
      ctx.globalCompositeOperation = 'source-over';
      ctx.drawImage(rec.glyph, 0, 0, w, h);
    }
    // MapLibre v5 对 canvas 尺寸校验较严，统一传 ImageData
    m.addImage(id, ctx.getImageData(0, 0, w, h));
    ptypeTintCache.add(mapKey + '|' + id);
    return true;
  } catch (_) {
    return false; // 图标注册异常：下一轮再试
  }
}

function ensurePtypeIcons(m) {
  if (!pointIconStyleEnabled || !m) return;
  const pairs = neededPtypePairs();
  const types = new Set(pairs.map(p => p[0]));
  for (const t of types) {
    let rec = ptypeIconCache.get(t);
    if (!rec) {
      rec = { img: null, sil: null, glyph: null, failed: false };
      ptypeIconCache.set(t, rec);
      loadPtypeImages(t, rec, () => {
        if (rec.failed || !rec.img) { ptypeIconCache.delete(t); return; }
        for (const mm of ptypeMaps()) reregisterPtypeForMap(mm);
        if (map.isStyleLoaded && map.isStyleLoaded()) refreshData(map);
      });
      continue;
    }
    if (!rec.img) continue;
    for (const [tt, color] of pairs) if (tt === t) registerPtypeIcon(m, t, rec, color);
  }
}

// 图片解码完成：把该地图当前需要的组合全部补注册
function reregisterPtypeForMap(m) {
  if (!pointIconStyleEnabled) return;
  for (const [t, color] of neededPtypePairs()) {
    const rec = ptypeIconCache.get(t);
    if (rec && rec.img) registerPtypeIcon(m, t, rec, color);
  }
}

// 等待所有需要的类型图标位图解码完成（导出前等待，避免离屏首块没有图标）
function ensurePtypeIconsReady() {
  const types = new Set(neededPtypePairs().map(p => p[0]));
  const jobs = [];
  for (const t of types) {
    let rec = ptypeIconCache.get(t);
    if (rec && rec.img) continue;
    if (!rec) {
      rec = { img: null, sil: null, glyph: null, failed: false };
      ptypeIconCache.set(t, rec);
    }
    // 素材缺失：resolve 后该类型退回圆点（rec.failed 由 loadPtypeImages 标记）
    jobs.push(new Promise(resolve => loadPtypeImages(t, rec, resolve)));
  }
  return Promise.all(jobs);
}

// feature 对应的已注册 iconId（未就绪返回 null → 该点先画普通圆点）
function photoIconFor(f) {
  const p = photoPathOf(f);
  if (!p) return null;
  if (!photoThumbsEnabled) return HEIC_ICON_ID; // 关闭缩略图：统一 📷
  if (isHeicPath(p)) return HEIC_ICON_ID;
  const rec = photoIcons.get(p);
  return rec && rec.img ? rec.iconId : null;
}

// ---------- 方向箭头图标（v0.33.3） ----------
// 文字 ">" 按基线定位、随字体度量漂移（对线居不稳的根因），改为 canvas 画燕尾箭头
// 注册成 icon-image：icon-anchor=center 精确骑跨线段中线，与字体/平台无关；
// 白色描边直接烘进图片（先画白色粗描边再画彩色箭体）。按颜色缓存，同步绘制无异步解码。
function arrowIconId(color) { return 'arrow-' + ptypeColorKey(color); }

function registerArrowIcon(m, color) {
  const id = arrowIconId(color);
  if (m.hasImage(id)) return;
  const S = 64;
  const cv = document.createElement('canvas');
  cv.width = cv.height = S;
  const ctx = cv.getContext('2d');
  ctx.lineCap = 'round';
  ctx.lineJoin = 'round';
  const stroke = () => {
    ctx.beginPath();
    ctx.moveTo(S * 0.34, S * 0.24);
    ctx.lineTo(S * 0.68, S * 0.5);
    ctx.lineTo(S * 0.34, S * 0.76);
    ctx.stroke();
  };
  ctx.strokeStyle = '#ffffff'; // 白色描边底层
  ctx.lineWidth = S * 0.26;
  stroke();
  ctx.strokeStyle = color || '#ff5722'; // 彩色箭体
  ctx.lineWidth = S * 0.14;
  stroke();
  try { m.addImage(id, ctx.getImageData(0, 0, S, S)); } catch (_) { /* 样式未就绪时下一轮重试 */ }
}

// 为当前需要箭头的条目（arrows/dasharrows 风格）注册对应颜色的箭头图标
function ensureArrowIcons(m) {
  for (const e of entries) {
    if (!e.visible) continue;
    const ls = (e.style && e.style.lineStyle) || 'solid';
    if (ls !== 'arrows' && ls !== 'dasharrows') continue;
    registerArrowIcon(m, e.style.color || '#ff5722');
  }
}

function buildTracksFC(m) {
  const offs = offsetsFor(m);
  const fc = { type: 'FeatureCollection', features: [] };
  for (const e of orderedEntries()) {
    const renderOrder = fc.features.length;
    const off = offs.get(e.id) || 0;
    for (const f of e.fc.features) {
      const props = Object.assign({}, f.properties, entryStyleProps(e, m, renderOrder));
      // 类型图标（v0.26.0）：开关开启且点位有已启用类型时，用类型图标替代圆点
      // 没有有效类型的点位回退到默认图标（开关开启时）；
      // 颜色取点位颜色（labelColor，与圆点/字体同口径），无则回退线路色，
      // 图片尚未注册时保持 false，先画圆点，解码完成后自动重绘
      const rawType = (typeof props.type === 'string') ? props.type : '';
      const ptype = (rawType && pointTypeDef(rawType)) ? rawType : DEFAULT_PTYPE_ICON;
      const iconColor = (e.style && e.style.iconDefaultColor)
        ? pointTypeColor(ptype) // 图标使用默认色（v0.29.0）
        : props.labelColor || props.entryColor || '#ff5722';
      const useIcon = !!(pointIconStyleEnabled && m && m.hasImage(ptypeTintedId(ptype, iconColor)));
      if (useIcon) props.pointTypeIcon = ptypeTintedId(ptype, iconColor);
      const pic = photoIconFor(f);
      if (pic) {
        // 图标样式下不铺整张缩略图（会盖住图标），改为右上角 📷 小徽标
        if (useIcon) props.photoBadge = true;
        else props.photoIcon = pic;
      }
      // 方向箭头（v0.33.3 canvas 图标）：箭头按轨迹颜色注册，feature 带 arrowIcon 引用
      const ls = (e.style && e.style.lineStyle) || 'solid';
      if (ls === 'arrows' || ls === 'dasharrows') {
        props.arrowIcon = arrowIconId(props.entryColor || '#ff5722');
      }
      fc.features.push({
        type: 'Feature',
        geometry: translatedGeom(m, f.geometry, off),
        properties: props,
      });
    }
    // 线段风格「只显示定位点」（v0.32.0）：线不画（图层按 lineStyle 过滤），
    // 轨迹顶点汇总为一个 MultiPoint 要素交给 tracks-vertices 圆点层
    if ((e.style.lineStyle || 'solid') === 'points') {
      const verts = [];
      for (const f of e.fc.features) {
        const g = f.geometry || {};
        const lines = g.type === 'LineString' ? [g.coordinates]
          : g.type === 'MultiLineString' ? g.coordinates : [];
        for (const c of lines) for (const p of c) verts.push(p);
      }
      if (verts.length) {
        fc.features.push({
          type: 'Feature',
          geometry: translatedGeom(m, { type: 'MultiPoint', coordinates: verts }, off),
          properties: Object.assign({ vertex: true }, entryStyleProps(e, m, renderOrder)),
        });
      }
    }
  }
  return fc;
}

// ---------- 线路重叠偏移（v1.5.0） ----------
// 开关与参数（设置弹窗持久化）：enabled/direction(alternate/left/right)/distPx(3–10)
let overlapEnabled = false;
let overlapDirection = 'alternate';
let overlapPx = 4;
const EMPTY_OFFSETS = new Map();
const offsetStore = new WeakMap(); // map → Map<entryId, px>（主地图与导出地图分别计算）
const offsetSigCache = new WeakMap(); // map → {sig, zoom}（未变化跳过重算）

function offsetsFor(m) {
  return offsetStore.get(m) || EMPTY_OFFSETS;
}

// 条目屏幕采样点（minStepPx 抽稀控制耗时，不明显丢失长重叠）
function sampleEntryScreenPoints(m, e, minStepPx) {
  const pts = [];
  for (const line of entryLines(e)) {
    let last = null;
    for (const c of line) {
      const p = m.project([c[0], c[1]]);
      if (last && Math.abs(p.x - last.x) < minStepPx && Math.abs(p.y - last.y) < minStepPx) continue;
      pts.push([p.x, p.y]);
      last = p;
    }
  }
  return pts;
}

// 空间网格 + 半径检测：返回 "idA|idB"（idA<idB）重叠对集合
// 同一对需 ≥2 个采样命中，避免单点交叉误报
function detectOverlapPairs(list, radiusPx) {
  const cell = Math.max(4, radiusPx);
  const grid = new Map(); // "cx,cy" → [{id,x,y}]
  const hits = new Map();
  for (const it of list) {
    for (const [x, y] of it.points) {
      const cx = Math.floor(x / cell), cy = Math.floor(y / cell);
      for (let dx = -1; dx <= 1; dx++) {
        for (let dy = -1; dy <= 1; dy++) {
          const arr = grid.get((cx + dx) + ',' + (cy + dy));
          if (!arr) continue;
          for (const p of arr) {
            if (p.id === it.id) continue;
            const ddx = p.x - x, ddy = p.y - y;
            if (ddx * ddx + ddy * ddy <= radiusPx * radiusPx) {
              const k = p.id < it.id ? p.id + '|' + it.id : it.id + '|' + p.id;
              hits.set(k, (hits.get(k) || 0) + 1);
            }
          }
        }
      }
      const key = cx + ',' + cy;
      let arr = grid.get(key);
      if (!arr) { arr = []; grid.set(key, arr); }
      arr.push({ id: it.id, x, y });
    }
  }
  const out = new Set();
  for (const [k, n] of hits) {
    if (n >= 2) out.add(k);
  }
  return out;
}

// 偏移分配（纯函数）：有重叠的条目按列表顺序 0,+d,-d,+2d,-2d（alternate）；
// left 全部负递增 / right 全部正递增（正值 = 屏幕向右，与行进方向无关）。
// 无重叠条目恒 0。
function assignOffsets(listOrderIds, overlapped, direction, d) {
  const out = new Map();
  let i = 0;
  for (const id of listOrderIds) {
    if (!overlapped.has(id)) { out.set(id, 0); continue; }
    let v;
    if (i === 0) v = 0;
    else if (direction === 'left') v = -d * i;
    else if (direction === 'right') v = d * i;
    else v = (i % 2 === 1 ? 1 : -1) * d * Math.ceil(i / 2);
    out.set(id, v);
    i++;
  }
  return out;
}

// 按当前 zoom 重算各条目显示偏移；数据/可见性/样式/参数未变且 zoom 未变则跳过
function recomputeOffsets(m) {
  const zoom = m.getZoom();
  const sig = overlapEnabled + '|' + overlapDirection + '|' + overlapPx + '|' +
    entries.map(e => e.id + ':' + e.visible + ':' + e.style.lineWidth).join(',');
  const prev = offsetSigCache.get(m);
  if (prev && prev.sig === sig && Math.abs(prev.zoom - zoom) < 0.01) return;
  if (!overlapEnabled) {
    offsetStore.set(m, EMPTY_OFFSETS);
    offsetSigCache.set(m, { sig, zoom });
    return;
  }
  // 仅 visible 且含线的条目参与检测
  const list = [];
  for (const e of entries) {
    if (!e.visible) continue;
    if (entryLines(e).length === 0) continue;
    list.push({ id: e.id, points: sampleEntryScreenPoints(m, e, 2) });
  }
  let maxLW = 3;
  for (const e of entries) if (e.style.lineWidth > maxLW) maxLW = e.style.lineWidth;
  const radius = maxLW / 2 + 2; // 容差 = 线宽一半 + 2px
  const pairs = detectOverlapPairs(list, radius);
  const overlapped = new Set();
  for (const k of pairs) for (const id of k.split('|')) overlapped.add(Number(id));
  offsetStore.set(m, assignOffsets(list.map(x => x.id), overlapped, overlapDirection, overlapPx));
  offsetSigCache.set(m, { sig, zoom });
}

// 参数或开关变化：清全部地图的 sig 缓存强制重算并重绘
function overlapParamsChanged() {
  recomputeOffsets(map);
  refreshData(map);
}

// ---------- 地图 ----------
const map = new maplibregl.Map({
  container: 'map',
  style: FALLBACK_STYLE,
  center: CENTER,
  zoom: 9,
  attributionControl: { compact: true },
});

// 样式就绪标记：isStyleLoaded() 在瓦片源加载完成前也会返回 false，
// 直接用它做门禁会让数据层一直等待（启动后线路/点位不显示的根因）。
map.on('load', () => { map.__dataReady = true; });
map.on('style.load', () => { map.__dataReady = true; });
map.addControl(new maplibregl.NavigationControl(), 'top-left');
map.addControl(new maplibregl.ScaleControl(), 'bottom-right');

// 拉取 style 并校验是合法 v8 样式；失败则抛错
async function fetchWithTimeout(url, ms) {
  const ctl = new AbortController();
  const t = setTimeout(() => ctl.abort(), ms);
  try {
    return await fetch(url, { cache: 'no-cache', signal: ctl.signal });
  } finally {
    clearTimeout(t);
  }
}

async function fetchStyle(url) {
  const resp = await fetchWithTimeout(url, 20000);
  if (!resp.ok) throw new Error('HTTP ' + resp.status);
  const style = await resp.json();
  if (!style || style.version !== 8 || !Array.isArray(style.layers)) {
    throw new Error('非法 style JSON');
  }
  return style;
}

async function applyBase(id) {
  currentMapId = id;
  if (!id || id === 'none') {
    // 无地图模式：空白兜底 style，轨迹点位照常
    basemapBroken = false;
    currentMapId = 'none';
    map.setStyle(FALLBACK_STYLE, { diff: false });
    refreshStatus();
    return;
  }
  try {
    const style = await fetchStyle(styleURL(id));
    basemapBroken = false;
    map.setStyle(style, { diff: false });
  } catch (e) {
    console.warn('style 加载失败，使用兜底样式:', e);
    enterFallback('底图样式加载失败');
  }
  refreshStatus();
}

function enterFallback(reason) {
  if (!basemapBroken) {
    basemapBroken = true;
    currentMapId = 'none';
    mapSelect.value = 'none';
    console.warn(reason + '，已切换为空白底图');
    map.setStyle(FALLBACK_STYLE, { diff: false });
    setStatus('底图不可用，已切换为无地图', 'warn');
  }
}

// 底图矢量 source 出错 → 切兜底
map.on('error', (e) => {
  const src = e && e.sourceId;
  if (src === 'osm' || src === 'dem') {
    enterFallback('底图瓦片服务不可用');
  }
});

// ---------- 数据图层（每次 setStyle 后重挂；可见性用 filter，不删数据） ----------
// m 参数化：主地图与导出用离屏地图复用同一套图层定义。
function visFilter(geomType) {
  // Point 图层只画 renderPoints 的条目（轨迹拆分条目内部保留点位但不渲染）
  const ids = (geomType === 'Point')
    ? entries.filter(e => e.visible && e.renderPoints).map(e => e.id)
    : visibleIds();
  const f = ['all',
    ['==', ['geometry-type'], geomType],
    ['in', ['get', 'entryId'], ['literal', ids]]];
  // 标记点位详情面板逐点隐藏（feature properties.hidden，仅会话内，不影响导出）
  if (geomType === 'Point') f.push(['!=', ['get', 'hidden'], true]);
  return f;
}

function entryLineLayerDef(e, casing) {
  const dashed = ['dashed', 'dasharrows'].includes((e.style && e.style.lineStyle) || 'solid');
  const def = {
    id: `entry-${casing ? 'casing' : 'line'}-${e.id}`,
    type: 'line', source: 'tracks',
    filter: ['all', ['==', ['geometry-type'], 'LineString'], ['in', ['get', 'entryId'], ['literal', visibleIds()]]],
    layout: { 'line-cap': dashed ? 'butt' : 'round', 'line-join': 'round' },
    paint: {
      'line-color': casing ? '#ffffff' : ['coalesce', ['get', 'entryColor'], '#ff5722'],
      'line-width': casing ? ['+', 3, ['coalesce', ['get', 'lineWidth'], 3]] : ['coalesce', ['get', 'lineWidth'], 3],
      'line-opacity': casing ? ['*', 0.9, ['coalesce', ['get', 'lineOpacity'], 1]] : ['coalesce', ['get', 'lineOpacity'], 1],
    },
  };
  if (dashed) def.paint['line-dasharray'] = [2.5, 1.5];
  return def;
}

function syncEntryLineLayers(m) {
  for (const lid of ['tracks-line-casing', 'tracks-line', 'tracks-line-dash-casing', 'tracks-line-dash']) {
    if (m.getLayer(lid)) m.setFilter(lid, ['==', ['get', 'entryId'], ['literal', []]]);
  }
  const ordered = orderedEntries();
  const orderKey = ordered.map(e => `${e.id}:${(e.style && e.style.lineStyle) || 'solid'}`).join('|');
  if (m.__entryLineOrderKey === orderKey) return;
  for (const lid of m.__entryLineLayerIds || []) {
    if (m.getLayer(lid)) m.removeLayer(lid);
  }
  const ids = [];
  const before = m.getLayer('tracks-arrows') ? 'tracks-arrows' : undefined;
  for (const e of ordered) {
    if ((e.style && e.style.lineStyle) === 'points') continue;
    for (const casing of [true, false]) {
      const def = entryLineLayerDef(e, casing);
      m.addLayer(def, before);
      ids.push(def.id);
    }
  }
  m.__entryLineLayerIds = ids;
  m.__entryLineOrderKey = orderKey;
}

function ensureDataLayers(m) {
  if (!m.getSource('tracks')) {
    m.addSource('tracks', { type: 'geojson', data: buildTracksFC() });
  }
  if (!m.getSource('markers')) {
    m.addSource('markers', { type: 'geojson', data: buildMarkersFC() });
  }
  if (!m.getLayer('tracks-line-casing')) {
    m.addLayer({
      id: 'tracks-line-casing', type: 'line', source: 'tracks',
      filter: visFilter('LineString'),
      layout: { 'line-cap': 'round', 'line-join': 'round' },
      paint: {
        'line-color': '#ffffff',
        'line-width': ['+', 3, ['coalesce', ['get', 'lineWidth'], 3]],
        'line-opacity': ['*', 0.9, ['coalesce', ['get', 'lineOpacity'], 1]],
      },
    });
  }
  if (!m.getLayer('tracks-line')) {
    m.addLayer({
      id: 'tracks-line', type: 'line', source: 'tracks',
      filter: visFilter('LineString'),
      layout: { 'line-cap': 'round', 'line-join': 'round' },
      paint: {
        'line-color': ['coalesce', ['get', 'entryColor'], '#ff5722'],
        'line-width': ['coalesce', ['get', 'lineWidth'], 3],
        'line-opacity': ['coalesce', ['get', 'lineOpacity'], 1],
      },
    });
  }
  if (!m.getLayer('tracks-line-dash-casing')) {
    // 线段风格「虚线」专用描边（line-dasharray 不支持 data-driven，只能独立图层 + 过滤）
    m.addLayer({
      id: 'tracks-line-dash-casing', type: 'line', source: 'tracks',
      filter: ['in', ['get', 'lineStyle'], ['literal', ['dashed', 'dasharrows']]],
      layout: { 'line-cap': 'butt', 'line-join': 'round' },
      paint: {
        'line-color': '#ffffff',
        'line-width': ['+', 3, ['coalesce', ['get', 'lineWidth'], 3]],
        'line-opacity': ['*', 0.9, ['coalesce', ['get', 'lineOpacity'], 1]],
        'line-dasharray': [2.5, 1.5],
      },
    });
  }
  if (!m.getLayer('tracks-line-dash')) {
    m.addLayer({
      id: 'tracks-line-dash', type: 'line', source: 'tracks',
      filter: ['in', ['get', 'lineStyle'], ['literal', ['dashed', 'dasharrows']]],
      layout: { 'line-cap': 'butt', 'line-join': 'round' },
      paint: {
        'line-color': ['coalesce', ['get', 'entryColor'], '#ff5722'],
        'line-width': ['coalesce', ['get', 'lineWidth'], 3],
        'line-opacity': ['coalesce', ['get', 'lineOpacity'], 1],
        'line-dasharray': [2.5, 1.5],
      },
    });
  }
  if (!m.getLayer('tracks-arrows')) {
    // 线段风格「带方向箭头」（参考奥维）：canvas 燕尾箭头 icon，沿线排布；
    // icon-anchor 默认=图片几何中心，精确骑跨线段中线（左右超出线缘等距），
    // 白色描边已烘入图片；keep-upright=false 保证始终指向行进方向
    m.addLayer({
      id: 'tracks-arrows', type: 'symbol', source: 'tracks',
      filter: ['in', ['get', 'lineStyle'], ['literal', ['arrows', 'dasharrows']]],
      layout: {
        'icon-image': ['get', 'arrowIcon'],
        'symbol-placement': 'line',
        'symbol-spacing': 180, // 箭头间距（px）：约每 180px 一个，过密会糊成一片
        // 箭体 ink 高 ≈ 7 + 1.75×线宽 px（图标高 64px、ink 约占 33px）
        'icon-size': ['/', ['+', 7, ['*', 1.75, ['coalesce', ['get', 'lineWidth'], 3]]], 33],
        'icon-rotation-alignment': 'map',
        'icon-keep-upright': false,
        'icon-allow-overlap': true,
        'icon-ignore-placement': true,
      },
      paint: {
        'icon-opacity': ['coalesce', ['get', 'lineOpacity'], 1],
      },
    });
  }
  syncEntryLineLayers(m);
  if (!m.getLayer('tracks-polygon')) {
    m.addLayer({
      id: 'tracks-polygon', type: 'fill', source: 'tracks',
      filter: visFilter('Polygon'),
      paint: {
        'fill-color': ['coalesce', ['get', 'entryColor'], '#ff5722'],
        'fill-opacity': 0.25,
        'fill-outline-color': ['coalesce', ['get', 'entryColor'], '#ff5722'],
      },
    });
  }
  if (!m.getLayer('tracks-vertices')) {
    // 线段风格「只显示定位点」：轨迹顶点小圆点（vertex 要素由 buildTracksFC 生成）
    m.addLayer({
      id: 'tracks-vertices', type: 'circle', source: 'tracks',
      filter: ['has', 'vertex'],
      paint: {
        'circle-radius': 3,
        'circle-color': ['coalesce', ['get', 'entryColor'], '#ff5722'],
        'circle-opacity': ['coalesce', ['get', 'lineOpacity'], 1],
        'circle-stroke-color': '#ffffff',
        'circle-stroke-width': 0.8,
      },
    });
  }
  if (!m.getLayer('tracks-point')) {
    m.addLayer({
      id: 'tracks-point', type: 'circle', source: 'tracks',
      filter: visFilter('Point'),
      paint: {
        'circle-radius': 6,
        'circle-color': ['coalesce', ['get', 'labelColor'], ['get', 'entryColor'], '#ff5722'],
        'circle-stroke-color': '#ffffff',
        'circle-stroke-width': 2,
      },
    });
  }
  if (!m.getLayer('tracks-point-icon')) {
    // 点位类型图标（v0.26.0）：着色位图（线路色），anchor=bottom 让针尖对准坐标
    m.addLayer({
      id: 'tracks-point-icon', type: 'symbol', source: 'tracks',
      filter: ['all', visFilter('Point'), ['has', 'pointTypeIcon']],
      layout: {
        'icon-image': ['get', 'pointTypeIcon'],
        'icon-size': 1,
        'icon-anchor': 'bottom',
        'icon-allow-overlap': true,
        'icon-ignore-placement': true,
        'symbol-sort-key': 1,
      },
      paint: {
        'icon-opacity': 1,
      },
    });
  }
  if (!m.getLayer('tracks-point-label')) {
    m.addLayer({
      id: 'tracks-point-label', type: 'symbol', source: 'tracks',
      filter: visFilter('Point'),
      layout: {
        'text-field': ['coalesce', ['get', 'name'], ''],
        'text-size': ['coalesce', ['get', 'labelSize'], 12],
        'text-variable-anchor': ['top', 'bottom', 'left', 'right', 'top-left', 'top-right', 'bottom-left', 'bottom-right'],
        'text-radial-offset': 1.1,
        'text-justify': 'auto',
        'symbol-sort-key': 1, // 点位标注优先于里程标注
        'text-optional': true,
      },
      paint: {
        'text-color': ['coalesce', ['get', 'labelColor'], '#c63f12'],
        'text-halo-color': '#ffffff',
        'text-halo-width': 1.4,
      },
    });
  }
  if (!m.getLayer('tracks-photo')) {
    // 点位照片缩略图：photoIcon 属性 data-driven（同一 tracks source，自然继承重叠偏移预平移与逐点显隐）
    m.addLayer({
      id: 'tracks-photo', type: 'symbol', source: 'tracks',
      filter: photoThumbFilter(),
      layout: {
        'icon-image': ['get', 'photoIcon'],
        'icon-size': 1,
        'icon-allow-overlap': true,
        'icon-ignore-placement': true,
      },
    });
  }
  if (!m.getLayer('tracks-photo-badge')) {
    // 照片小徽标（v0.26.0 降级方案）：图标样式开启时，有照片的点位在图标右上角叠一个 📷 小徽标
    m.addLayer({
      id: 'tracks-photo-badge', type: 'symbol', source: 'tracks',
      filter: ['all', visFilter('Point'), ['has', 'photoBadge']],
      layout: {
        'icon-image': HEIC_ICON_ID,
        'icon-size': 0.45,
        'icon-anchor': 'bottom-left',
        'icon-allow-overlap': true,
        'icon-ignore-placement': true,
      },
      paint: {
        // icon-offset 是 paint 属性（放 layout 会触发样式校验异常，整条数据链会被中断）
        'icon-offset': [14, 4],
      },
    });
  }
  if (!m.getLayer('markers-circle')) {
    m.addLayer({
      id: 'markers-circle', type: 'circle', source: 'markers',
      paint: {
        'circle-radius': 4,
        'circle-color': ['coalesce', ['get', 'markerColor'], '#333333'],
        'circle-stroke-color': '#ffffff',
        'circle-stroke-width': 1.5,
      },
    });
  }
  if (!m.getLayer('markers-label')) {
    m.addLayer({
      id: 'markers-label', type: 'symbol', source: 'markers',
      layout: {
        'text-field': ['get', 'label'],
        'text-size': ['coalesce', ['get', 'markerSize'], 10],
        'text-variable-anchor': ['top', 'bottom', 'left', 'right'],
        'text-radial-offset': 0.8,
        'text-justify': 'auto',
        'symbol-sort-key': 2, // 低于点位标注，遮挡时优先隐藏里程标注
        'text-optional': true,
      },
      paint: {
        'text-color': ['coalesce', ['get', 'markerColor'], '#333333'],
        'text-halo-color': '#ffffff',
        'text-halo-width': 1.2,
      },
    });
  }
  applyLabelOverlap(m);
  applyPtypeIconStyle(m);
}

// 图标大小/透明度同步到指定地图（主地图与导出离屏地图共用；照片小徽标随图标同比例缩放）
function applyPtypeIconStyle(m) {
  if (m.getLayer('tracks-point-icon')) {
    m.setLayoutProperty('tracks-point-icon', 'icon-size', ptypeIconSize);
    m.setPaintProperty('tracks-point-icon', 'icon-opacity', ptypeIconOpacity);
  }
  if (m.getLayer('tracks-photo-badge')) {
    m.setLayoutProperty('tracks-photo-badge', 'icon-size', 0.45 * ptypeIconSize);
    m.setPaintProperty('tracks-photo-badge', 'icon-opacity', ptypeIconOpacity);
  }
}

// 标记点位名称显示方式（auto 智能避让 / hide 不显示 / force 强制全显示）同步到指定地图
// （主地图与导出离屏地图共用）。只作用于点位名称标注；里程标注由「里程标记」间隔独立控制。
let pointLabelMode = 'auto';
function applyLabelOverlap(m) {
  if (!m.getLayer('tracks-point-label')) return;
  m.setLayoutProperty('tracks-point-label', 'visibility', pointLabelMode === 'hide' ? 'none' : 'visible');
  const force = pointLabelMode === 'force';
  m.setLayoutProperty('tracks-point-label', 'text-allow-overlap', force);
  m.setLayoutProperty('tracks-point-label', 'text-ignore-placement', force);
}

// 照片缩略图图层过滤：与点位同口径（可见/renderPoints/逐点 hidden）+ 有已注册 photoIcon
function photoThumbFilter() {
  const f = visFilter('Point');
  f.push(['has', 'photoIcon']);
  return f;
}

// 数据/可见性/标记间隔变化后刷新 source 数据与可见性 filter
function refreshData(m) {
  // 样式未就绪时（启动阶段恢复缓存条目常见）addSource 会抛 “Style is not done loading.”，
  // 一次异常就会中断整串缓存恢复——先挂到 load 上再刷新。
  if (m && !m.__dataReady) {
    if (!m._pendingRefresh) {
      m._pendingRefresh = true;
      const go = () => { m._pendingRefresh = false; m.__dataReady = true; refreshData(m); };
      m.once('load', go);
      m.once('style.load', go);
    }
    return;
  }
  ensureDataLayers(m);
  try { ensurePtypeIcons(m); } catch (_) { /* 图标注册异常不阻断数据刷新 */ }
  try { ensureArrowIcons(m); } catch (_) { /* 箭头注册异常不阻断数据刷新 */ }
  recomputeOffsets(m); // 重叠偏移（sig 未变跳过）
  try { syncPhotoIcons(m); } catch (_) { /* 缩略图注册异常不阻断数据刷新 */ }
  const tracks = m.getSource('tracks');
  if (tracks) tracks.setData(buildTracksFC(m));
  const markers = m.getSource('markers');
  if (markers) markers.setData(buildMarkersFC(m));
  for (const [layerId, geomType] of [
    ['tracks-polygon', 'Polygon'],
    ['tracks-point', 'Point'],
    ['tracks-point-label', 'Point'],
  ]) {
    if (!m.getLayer(layerId)) continue;
    const f = visFilter(geomType);
    // 有缩略图/类型图标的点位不再画普通圆点（标注保留）
    if (layerId === 'tracks-point') f.push(['!', ['has', 'photoIcon']], ['!', ['has', 'pointTypeIcon']]);
    m.setFilter(layerId, f);
  }
  // 线段方向箭头与「只显示定位点」的顶点过滤
  if (m.getLayer('tracks-arrows')) {
    const f = visFilter('LineString');
    f.push(['in', ['get', 'lineStyle'], ['literal', ['arrows', 'dasharrows']]]);
    m.setFilter('tracks-arrows', f);
  }
  if (m.getLayer('tracks-vertices')) {
    m.setFilter('tracks-vertices', ['all',
      ['==', ['geometry-type'], 'Point'],
      ['has', 'vertex'],
      ['in', ['get', 'entryId'], ['literal', visibleIds()]]]);
  }
  if (m.getLayer('tracks-photo')) m.setFilter('tracks-photo', photoThumbFilter());
  if (m.getLayer('tracks-point-icon')) {
    const f = visFilter('Point'); f.push(['has', 'pointTypeIcon']);
    m.setFilter('tracks-point-icon', f);
  }
  if (m.getLayer('tracks-photo-badge')) {
    const f = visFilter('Point'); f.push(['has', 'photoBadge']);
    m.setFilter('tracks-photo-badge', f);
  }
  refreshSelLayers(m);
}

// ---------- 选中子线高亮（v1.5.0）：独立 source/layer 置顶 ----------
// 真实轨迹 fc + 条目颜色，宽度 = 原线宽 +2px，偏移与 tracks-line 一致；
// 置于普通轨迹与 casing 之上、里程标注之下（markers-circle 之前插入）。
const selLayerIds = new Set(); // 当前已挂高亮的 entryId（每个 map 共享同一组 id，按 map 判存在）

function selLineFC(e, m) {
  const off = offsetsFor(m).get(e.id) || 0;
  const feats = [];
  for (const f of e.fc.features) {
    const t = (f.geometry || {}).type;
    if (t !== 'LineString' && t !== 'MultiLineString') continue;
    feats.push({
      type: 'Feature',
      geometry: translatedGeom(m, f.geometry, off), // 与 tracks-line 相同预平移
      properties: {
        entryColor: e.style.color,
        selWidth: e.style.lineWidth + 2,
        selOpacity: e.style.lineOpacity,
      },
    });
  }
  return { type: 'FeatureCollection', features: feats };
}

function refreshSelLayers(m) {
  if (!m || (m.isStyleLoaded && !m.isStyleLoaded())) return;
  // 清除已不选中/已删除/已隐藏的高亮
  for (const id of [...selLayerIds]) {
    const e = entries.find(x => x.id === id);
    const keep = e && e.visible && selectedIds.includes(id) &&
      (e.style.lineStyle || 'solid') !== 'points' && // 「只显示定位点」不画选中高亮线
      e.fc.features.some(f => ['LineString', 'MultiLineString'].includes((f.geometry || {}).type));
    if (keep) continue;
    for (const lid of ['sel-line-' + id, 'sel-line-casing-' + id]) {
      if (m.getLayer(lid)) m.removeLayer(lid);
    }
    if (m.getSource('sel-line-' + id)) m.removeSource('sel-line-' + id);
    selLayerIds.delete(id);
  }
  for (const id of selectedIds) {
    const e = entries.find(x => x.id === id);
    if (!e || !e.visible || (e.style.lineStyle || 'solid') === 'points') continue;
    const fc = selLineFC(e, m);
    if (!fc.features.length) continue;
    const srcId = 'sel-line-' + id;
    const src = m.getSource(srcId);
    if (src) src.setData(fc);
    else m.addSource(srcId, { type: 'geojson', data: fc });
    const paint = {
      'line-color': ['coalesce', ['get', 'entryColor'], '#ff5722'],
      'line-width': ['coalesce', ['get', 'selWidth'], 5],
      'line-opacity': ['coalesce', ['get', 'selOpacity'], 1],
    };
    const layout = { 'line-cap': 'round', 'line-join': 'round' };
    const before = m.getLayer('markers-circle') ? 'markers-circle' : undefined;
    if (!m.getLayer('sel-line-casing-' + id)) {
      m.addLayer({
        id: 'sel-line-casing-' + id, type: 'line', source: srcId, layout,
        paint: Object.assign({}, paint, {
          'line-color': '#ffffff',
          'line-width': ['+', 3, ['coalesce', ['get', 'selWidth'], 5]],
          'line-opacity': ['*', 0.9, ['coalesce', ['get', 'selOpacity'], 1]],
        }),
      }, before);
    }
    if (!m.getLayer('sel-line-' + id)) {
      m.addLayer({ id: 'sel-line-' + id, type: 'line', source: srcId, layout, paint }, before);
    }
    selLayerIds.add(id);
  }
}

map.on('styledata', () => { ensureDataLayers(map); refreshData(map); ensureMeasureLayers(); refreshMeasure(); });
map.on('load', () => { ensureDataLayers(map); refreshData(map); });
// zoom 变化重算重叠偏移并重绘（marker 法线同步更新）
map.on('zoomend', () => { refreshData(map); });

// 照片缩略图点击 → 查看浮层
map.on('click', 'tracks-photo', (e) => {
  const f = e.features && e.features[0];
  if (!f || !f.properties) return;
  const p = f.properties.photo;
  if (p) openPhotoView(p, f.properties.name || '照片');
});
// 缩略图悬停指针
map.on('mouseenter', 'tracks-photo', () => { map.getCanvas().style.cursor = 'pointer'; });
map.on('mouseleave', 'tracks-photo', () => { if (!mapPickMode) map.getCanvas().style.cursor = ''; });

// ---------- 照片查看浮层（旋转仅显示层，不写回不持久化） ----------
let photoViewDeg = 0;

async function openPhotoView(path, name) {
  if (/\.heic$/i.test(path)) {
    setStatus('HEIC 格式不支持预览', 'warn');
    return;
  }
  if (!window.go || !window.go.main || !window.go.main.App || !window.go.main.App.PhotoView) return;
  try {
    const url = await window.go.main.App.PhotoView(path);
    photoViewDeg = 0;
    applyPhotoViewRotate();
    document.getElementById('photo-view-img').src = url;
    document.getElementById('photo-view-title').textContent = name || '照片';
    document.getElementById('photo-view-modal').hidden = false;
  } catch (err) {
    setStatus('照片不可读: ' + (err.message || err), 'warn');
  }
}

function applyPhotoViewRotate() {
  const img = document.getElementById('photo-view-img');
  img.style.transform = `rotate(${photoViewDeg}deg)`;
  // 旋转 90/270 时交换最大宽高约束，避免超出浮层
  const rotated = photoViewDeg % 180 !== 0;
  img.style.maxWidth = rotated ? '60vh' : '70vw';
  img.style.maxHeight = rotated ? '70vw' : '60vh';
}

document.getElementById('photo-view-rotate').addEventListener('click', () => {
  photoViewDeg = (photoViewDeg + 90) % 360;
  applyPhotoViewRotate();
});
document.getElementById('photo-view-close').addEventListener('click', () => {
  document.getElementById('photo-view-modal').hidden = true;
});
document.getElementById('photo-view-modal').addEventListener('click', (ev) => {
  if (ev.target === ev.currentTarget) ev.currentTarget.hidden = true; // 点击遮罩关闭
});

// 点位 popup
map.on('click', 'tracks-point', (e) => {
  const f = e.features && e.features[0];
  if (!f) return;
  const c = f.geometry.coordinates;
  const name = (f.properties && f.properties.name) || '（未命名）';
  new maplibregl.Popup()
    .setLngLat(c.slice(0, 2))
    .setHTML(`<b>${escapeHtml(name)}</b><br>经度 ${c[0].toFixed(6)}<br>纬度 ${c[1].toFixed(6)}${c.length > 2 ? '<br>高程 ' + c[2].toFixed(1) + ' m' : ''}`)
    .addTo(map);
});
map.on('mouseenter', 'tracks-point', () => { map.getCanvas().style.cursor = 'pointer'; });
map.on('mouseleave', 'tracks-point', () => { map.getCanvas().style.cursor = ''; });

function escapeHtml(s) {
  return String(s).replace(/[&<>"']/g, ch => ({
    '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;',
  }[ch]));
}

// ---------- 侧栏 ----------
// 列表显示名：多线子线去掉「原始文件名+:」前缀；单线子线（名=文件名）取真实线段名。
// entry.name 保留完整标识供分析/导出/缓存兼容。
function childDisplayName(e) {
  const g = groups.find(x => x.id === e.groupId);
  if (g && e.name.startsWith(g.name + ':')) {
    return e.name.slice(g.name.length + 1);
  }
  if (g && e.name === g.name && !e.isMarker) {
    // 单线子项：fc 第一个 LineString/MultiLineString 的真实线段名，空则「线段1」
    for (const f of e.fc.features) {
      const t = (f.geometry || {}).type;
      if (t === 'LineString' || t === 'MultiLineString') {
        return (f.properties && String(f.properties.name || '').trim()) || '线段1';
      }
    }
    return '线段1';
  }
  return e.name;
}

// ---------- 线段重命名（v0.23.0） ----------
// 显示名只是表象：线要素的 properties.name 才是点位归属/导出/详情分析的口径，
// 所以改名要同时改写线要素 name、组内点位 tracks 引用，并同步会话缓存（childKey 不变）。
// 返回是否真的改名（空名/未变/标记点位返回 false）。
function applyEntryName(e, rawName, persist) {
  if (!e || e.isMarker) return false;
  const g = groups.find(x => x.id === e.groupId);
  const trimmed = String(rawName || '').trim();
  if (!trimmed) return false; // 空名回退原名
  const oldDisplay = childDisplayName(e);
  if (trimmed === oldDisplay) return false;
  // 组内重名：自动追加序号，避免两部分析/点位归属混淆
  let finalName = trimmed;
  if (g) {
    const others = groupEntries(g).filter(x => x.id !== e.id && !x.isMarker);
    let n = 2;
    while (others.some(x => childDisplayName(x) === finalName)) {
      finalName = `${trimmed} (${n++})`;
    }
  }
  const oldTrack = entryTrackName(e);
  // 1) 线要素名称（详情/分析/导出/点位归属都按它匹配）
  for (const f of e.fc.features) {
    const t = (f.geometry || {}).type;
    if (t === 'LineString' || t === 'MultiLineString') {
      f.properties = f.properties || {};
      f.properties.name = finalName;
    }
  }
  // 2) 组内点位 tracks 引用同步替换（否则点位会从这条线“消失”）
  if (oldTrack) {
    for (const other of (g ? groupEntries(g) : [e])) {
      for (const f of other.fc.features) {
        const tr = f.properties && f.properties.tracks;
        if (Array.isArray(tr)) {
          for (let i = 0; i < tr.length; i++) if (tr[i] === oldTrack) tr[i] = finalName;
        }
      }
    }
  }
  // 3) 条目名：多线子项为「组名:轨迹名」前缀结构；单线子项 name 就是组名（显示取要素名）
  if (g && e.name.startsWith(g.name + ':')) e.name = g.name + ':' + finalName;
  if (persist && g) syncSessionGroup(g);
  return true;
}

function renameEntry(e, rawName) {
  if (!e) return false;
  const g = groups.find(x => x.id === e.groupId);
  if (!applyEntryName(e, rawName, true)) return false;
  refreshData(map);
  renderSidebar();
  if (g) refreshExportEstimateIfOpen();
  return true;
}

// 名字连击状态（侧栏会随选中重排，不能依赖 dblclick 事件）
let lastNameClick = { id: 0, at: 0 };
let nameClickTimer = null;

// 行内编辑：双击名字进入（单击仍是选中），Enter/失焦提交，Esc 取消
function beginRenameEntry(e, nameEl) {
  if (!nameEl || nameEl.dataset.editing === '1') return;
  nameEl.dataset.editing = '1';
  const input = document.createElement('input');
  input.type = 'text';
  input.className = 'track-rename-input';
  input.value = childDisplayName(e);
  nameEl.textContent = '';
  nameEl.appendChild(input);
  input.focus();
  input.select();
  let done = false;
  const finish = (commit) => {
    if (done) return;
    done = true;
    const v = input.value;
    const renamed = commit ? renameEntry(e, v) : false;
    input.remove();
    nameEl.dataset.editing = '';
    // 改名成功时 renameEntry 已重绘侧栏；未改名/取消/名字未变时也必须重绘，
    // 否则输入框移除后名字栏会留空（直接写 textContent 不可靠：期间侧栏可能已被
    // 选中逻辑重建，nameEl 指向的是已脱离文档的旧节点）。
    if (!renamed) {
      nameEl.textContent = childDisplayName(e);
      renderSidebar();
    }
  };
  input.addEventListener('click', (ev) => ev.stopPropagation());
  input.addEventListener('dblclick', (ev) => ev.stopPropagation());
  input.addEventListener('keydown', (ev) => {
    ev.stopPropagation(); // 避免触发地图快捷键
    if (ev.key === 'Enter') { ev.preventDefault(); finish(true); }
    else if (ev.key === 'Escape') { ev.preventDefault(); finish(false); }
  });
  input.addEventListener('blur', () => finish(true));
}

// ---------- 点位归属轨迹（v1.14.0）：properties.tracks 数组，空/缺省=全组共享 ----------
// 线段子项的归属名 = 其 fc 第一个线 feature 的 name（与拆分命名同口径）
function entryTrackName(e) {
  for (const f of e.fc.features) {
    const t = (f.geometry || {}).type;
    if (t === 'LineString' || t === 'MultiLineString') {
      const n = f.properties && String(f.properties.name || '').trim();
      if (n) return n;
    }
  }
  // 单线路未命名时，加载归属推导回退到文件名（即线段子项名），读取也必须使用同一回退。
  return String(e.name || '').trim();
}

// 点位是否归属该线段子项（v1.15.0：共享点位不再进线段详情/分析；
// 标记点位条目无线段名恒 false，但标记点位详情面板不走此过滤）
function pointVisibleForLineEntry(f, e) {
  const tracks = f.properties && f.properties.tracks;
  if (!Array.isArray(tracks) || tracks.length === 0) return false; // 共享/缺失不归属任何线段
  const tn = entryTrackName(e);
  return tn !== '' && tracks.includes(tn);
}

// 标记点位条目统计：点位总数 / 当前显示数（逐点 hidden 不计入显示数）
function markerPointStats(e) {  let total = 0, shown = 0;
  for (const f of e.fc.features) {
    const g = f.geometry || {};
    let n = 0;
    if (g.type === 'Point') n = 1;
    else if (g.type === 'MultiPoint') n = g.coordinates.length;
    if (!n) continue;
    total += n;
    if (!(f.properties && f.properties.hidden)) shown += n;
  }
  return { total, shown };
}

// 线段子项摘要：距离km ↗爬升↘下降（压缩单行，无单位 m；无高程显示 --）
function lineSummary(e) {
  const m = entryMetrics(e);
  const fmtM = v => v === null || v === undefined ? '--' : String(Math.round(v));
  if (!m) return '-- ↗--↘--';
  return `${parseFloat(m.km.toFixed(1))}km ↗${fmtM(m.ascent)}↘${fmtM(m.descent)}`;
}

// 子线行（checkbox/色块样式/线段名/×删除；点击选中详情）
function renderTrackRow(e) {
  const li = document.createElement('li');
  li.className = 'track-item';
  li.dataset.entryId = e.id;
  li.dataset.groupId = e.groupId || '';
  if (!e.isMarker) li.appendChild(makeOrderGrip('child', e.id, e.groupId));

  const cb = document.createElement('input');
  cb.type = 'checkbox';
  cb.checked = e.visible;
  cb.title = '显示/隐藏';
  cb.addEventListener('change', () => setEntryVisible(e.id, cb.checked));
  li.appendChild(cb);

  // 色块：线段子项=轨迹颜色；标记点位子项=点位颜色（labelColor），点击都开样式弹窗
  const sw = document.createElement('span');
  sw.className = 'track-color';
  sw.style.background = e.isMarker ? e.style.labelColor : e.style.color;
  sw.title = e.isMarker ? '点位样式设置' : '名称及样式设置';
  li.appendChild(sw);

  const info = document.createElement('div');
  info.className = 'track-info';
  const nm = document.createElement('div');
  nm.className = 'track-name';
  nm.textContent = childDisplayName(e);
  nm.title = '双击可重命名；' + e.name;
  nm.addEventListener('click', (ev) => {
    // 单击选中会立刻重排侧栏（详情面板开合会改变列表宽度），第二次点击常常
    // 已经落在别的元素上，浏览器也不会对重建后的元素触发 dblclick。
    // 因此：名字上的单击延迟 180ms 再生效，期间若来了第二次点击就直接进入重命名。
    const now = Date.now();
    if (lastNameClick.id === e.id && now - lastNameClick.at < 350) {
      if (nameClickTimer) { clearTimeout(nameClickTimer); nameClickTimer = null; }
      lastNameClick = { id: 0, at: 0 };
      ev.stopPropagation(); // 第二次点击不再切换选中
      ev.preventDefault();
      beginRenameEntry(e, nm);
      return;
    }
    lastNameClick = { id: e.id, at: now };
    ev.stopPropagation(); // 不冒泡给行，避免立刻重排
    if (nameClickTimer) clearTimeout(nameClickTimer);
    nameClickTimer = setTimeout(() => {
      nameClickTimer = null;
      lastNameClick = { id: 0, at: 0 };
      toggleSelect(e.id); // 延迟执行单击原本的选中行为
    }, 180);
  });
  const st = document.createElement('div');
  st.className = 'track-stats';
  if (e.isMarker) {
    const ps = markerPointStats(e);
    st.textContent = `点位 ${ps.total} · 显示 ${ps.shown}`;
  } else {
    st.textContent = lineSummary(e);
  }
  info.appendChild(nm);
  info.appendChild(st);
  li.appendChild(info);

  // 点击色块 → 样式弹窗；点击其他区域（非 checkbox/×）→ 切换选中态
  li.addEventListener('click', (ev) => {
    if (ev.target.closest('input,button')) return;
    if (ev.target.closest('.track-color')) {
      openStyleModal(e.id);
      return;
    }
    toggleSelect(e.id);
  });
  if (selectedIds.includes(e.id)) li.classList.add('selected');

  const rm = document.createElement('button');
  rm.className = 'track-remove';
  rm.textContent = '×';
  rm.title = '移除该子线（仅当前会话）';
  rm.addEventListener('click', () => removeEntry(e.id));
  li.appendChild(rm);
  return li;
}

function renderSidebar() {
  trackListEl.innerHTML = '';
  trackEmptyEl.style.display = entries.length ? 'none' : 'block';
  renderMapLegend(); // 地图右上角悬浮图例与列表同源刷新
  for (const g of groups) {
    const children = groupEntries(g);
    const li = document.createElement('li');
    li.className = 'fav-group';
    // ---------- 主文件行：组三态 checkbox / 展开折叠 / 文件名 / 📌 / ☆ ----------
    const head = document.createElement('div');
    head.className = 'group-row';
    head.dataset.groupId = g.id;
    head.appendChild(makeOrderGrip('group', g.id, g.id));

    const gcb = document.createElement('input');
    gcb.type = 'checkbox';
    const visCount = children.filter(c => c.visible).length;
    gcb.checked = visCount > 0 && visCount === children.length;
    gcb.indeterminate = visCount > 0 && visCount < children.length;
    gcb.title = '全选 / 全不选（该文件全部子线）';
    gcb.addEventListener('change', () => {
      const target = visCount < children.length; // 半选/全不选 → 全选
      for (const c of children) {
        if (c.visible !== target) setEntryVisible(c.id, target);
      }
      syncSessionGroup(g);
    });
    head.appendChild(gcb);

    const arrow = document.createElement('span');
    arrow.className = 'group-arrow';
    arrow.textContent = g.collapsed ? '▶' : '▼';
    head.appendChild(arrow);

    const nm = document.createElement('span');
    nm.className = 'group-name';
    nm.textContent = g.name;
    nm.title = g.name;
    head.appendChild(nm);

    // 📌 图钉：清除线路保护标记（清除未图钉组时保留；恢复与否不再由它决定）
    const pin = document.createElement('button');
    pin.type = 'button';
    pin.className = 'group-pin' + (g.pinned ? ' pinned' : '');
    pin.textContent = '📌';
    pin.title = g.pinned ? '取消图钉（「清除线路」时将被清除，当前条目不卸载）' : '图钉：「清除线路」时保留该文件';
    pin.addEventListener('click', ev => {
      ev.preventDefault();
      ev.stopPropagation();
      togglePinGroup(g);
    });
    head.appendChild(pin);

    // ⭐ 文件级收藏（与 📌 一致的彩色 emoji 风格）：保存完整原始 KML/GPX（非子 entry 序列化）
    const favPath = g.favoritePath || g.sourceFavorite;
    const fav = document.createElement('button');
    fav.type = 'button';
    fav.className = 'track-fav' + (favPath ? ' saved' : '');
    fav.textContent = '⭐';
    fav.title = favPath ? '已收藏（' + favPath + '）' : '收藏该文件（完整原始文件）';
    fav.setAttribute('aria-label', fav.title);
    if (favPath) {
      fav.disabled = true;
    } else {
      fav.addEventListener('click', ev => {
        ev.preventDefault();
        ev.stopPropagation();
        openFavModal(g.id);
      });
    }
    head.appendChild(fav);

    // 主文件点击只展开折叠（状态同步到会话缓存）
    head.addEventListener('click', ev => {
      if (ev.target.closest('input,button')) return;
      g.collapsed = !g.collapsed;
      renderSidebar();
      syncSessionGroup(g);
    });
    li.appendChild(head);

    // ---------- 子线 ----------
    if (!g.collapsed) {
      const ul = document.createElement('ul');
      ul.className = 'group-children';
      for (const e of children) ul.appendChild(renderTrackRow(e));
      li.appendChild(ul);
    }
    trackListEl.appendChild(li);
  }
}

let orderDrag = null;
let suppressOrderClick = false;
document.addEventListener('click', ev => {
  if (!suppressOrderClick) return;
  ev.preventDefault();
  ev.stopPropagation();
  suppressOrderClick = false;
}, true);

function makeOrderGrip(kind, id, groupId) {
  const grip = document.createElement('span');
  grip.className = 'order-grip';
  grip.textContent = '⠿';
  grip.title = kind === 'group' ? '按住拖动调整文件顺序' : '按住拖动调整本文件内线段顺序';
  grip.addEventListener('pointerdown', ev => {
    if (ev.button !== 0) return;
    ev.preventDefault();
    ev.stopPropagation();
    const row = ev.target.closest(kind === 'group' ? '.group-row' : '.track-item');
    orderDrag = { kind, id, groupId, pointerId: ev.pointerId, startX: ev.clientX, startY: ev.clientY,
      row, dragging: false, target: null };
  });
  return grip;
}

function clearOrderDropTarget() {
  document.querySelectorAll('.order-drop-before,.order-drop-after').forEach(el => {
    el.classList.remove('order-drop-before', 'order-drop-after');
  });
}

document.addEventListener('pointermove', ev => {
  const d = orderDrag;
  if (!d || ev.pointerId !== d.pointerId) return;
  if (!d.dragging) {
    if (Math.hypot(ev.clientX - d.startX, ev.clientY - d.startY) < 6) return;
    d.dragging = true;
    try { d.row.setPointerCapture(d.pointerId); } catch (_) {}
    d.row.classList.add('order-dragging');
    document.body.classList.add('order-drag-active');
  }
  clearOrderDropTarget();
  d.target = null;
  const hit = document.elementFromPoint(ev.clientX, ev.clientY);
  const row = hit && hit.closest(d.kind === 'group' ? '.group-row' : '.track-item');
  if (!row) return;
  const targetId = d.kind === 'group' ? row.dataset.groupId : row.dataset.entryId;
  if (!targetId || targetId === d.id) return;
  if (d.kind === 'child' && row.dataset.groupId !== d.groupId) return;
  d.target = { id: targetId, before: ev.clientY < row.getBoundingClientRect().top + row.getBoundingClientRect().height / 2 };
  row.classList.add(d.target.before ? 'order-drop-before' : 'order-drop-after');
});

function persistGroupsOrder() {
  if (!window.go || !window.go.main || !window.go.main.App || !window.go.main.App.SessionReorderGroups) return;
  const identities = groups.filter(g => g.cached).map(g => g.identity || g.sourcePath);
  window.go.main.App.SessionReorderGroups(JSON.stringify(identities))
    .catch(err => setStatus('文件顺序保存失败: ' + (err.message || err), 'warn'));
}

function applyOrderChange(kind, groupId, target) {
  if (kind === 'group') {
    const from = groups.findIndex(g => g.id === groupId);
    if (from < 0) return;
    const moving = groups.splice(from, 1)[0];
    let idx = groups.findIndex(g => g.id === target.id);
    if (idx < 0) return;
    if (!target.before) idx++;
    groups.splice(idx, 0, moving);
    persistGroupsOrder();
  } else {
    const g = groups.find(x => x.id === groupId);
    if (!g) return;
    const ids = g.childIds.filter(id => id !== target.movingId);
    const targetId = Number(target.id);
    let idx = ids.indexOf(targetId);
    if (idx < 0) return;
    if (!target.before) idx++;
    ids.splice(idx, 0, target.movingId);
    g.childIds = ids;
    syncSessionGroup(g);
  }
  renderSidebar();
  refreshData(map);
  refreshExportEstimateIfOpen();
}

document.addEventListener('pointerup', ev => {
  const d = orderDrag;
  if (!d || ev.pointerId !== d.pointerId) return;
  const target = d.target;
  const kind = d.kind, groupId = d.groupId, movingId = d.id;
  const didDrag = d.dragging;
  orderDrag = null;
  document.body.classList.remove('order-drag-active');
  d.row.classList.remove('order-dragging');
  clearOrderDropTarget();
  if (didDrag) {
    suppressOrderClick = true;
    setTimeout(() => { suppressOrderClick = false; }, 0);
  }
  if (didDrag && target) applyOrderChange(kind, groupId, { ...target, movingId });
});
document.addEventListener('pointercancel', () => {
  orderDrag = null;
  document.body.classList.remove('order-drag-active');
  document.querySelectorAll('.order-dragging').forEach(el => el.classList.remove('order-dragging'));
  clearOrderDropTarget();
});
document.addEventListener('lostpointercapture', () => {
  if (!orderDrag) return;
  orderDrag = null;
  document.body.classList.remove('order-drag-active');
  document.querySelectorAll('.order-dragging').forEach(el => el.classList.remove('order-dragging'));
  clearOrderDropTarget();
});

// 侧栏折叠与拖拽调宽
let sidebarWidth = 260; // 用户拖拽后的宽度（本次会话内保持）
document.getElementById('btn-collapse').addEventListener('click', () => {
  const sb = document.getElementById('sidebar');
  sb.classList.toggle('collapsed');
  if (sb.classList.contains('collapsed')) {
    sb.style.flexBasis = '';
  } else {
    sb.style.flexBasis = sidebarWidth + 'px';
  }
});
document.getElementById('sidebar-resize').addEventListener('mousedown', (ev) => {
  ev.preventDefault();
  const sb = document.getElementById('sidebar');
  const startX = ev.clientX;
  const startW = sb.getBoundingClientRect().width;
  const maxW = window.innerWidth * 0.5;
  const onMove = (e2) => {
    sidebarWidth = Math.round(Math.min(maxW, Math.max(160, startW + (e2.clientX - startX))));
    sb.style.flexBasis = sidebarWidth + 'px';
  };
  const onUp = () => {
    document.removeEventListener('mousemove', onMove);
    document.removeEventListener('mouseup', onUp);
  };
  document.addEventListener('mousemove', onMove);
  document.addEventListener('mouseup', onUp);
});

// ==================== 侧栏 tab 与收藏线路 ====================
let favTree = null;          // {dir, tree, error}
const favExpanded = new Set(); // 展开的目录 rel（刷新后保持，且随会话持久化）
let favExpandSaveTimer = null;
// 展开/折叠状态写入会话缓存（session.json）。未记录过的目录（含新出现的目录）默认折叠。
function persistFavExpanded() {
  if (favExpandSaveTimer) clearTimeout(favExpandSaveTimer);
  favExpandSaveTimer = setTimeout(() => {
    favExpandSaveTimer = null;
    const App = window.go && window.go.main && window.go.main.App;
    if (!App || !App.SaveFavExpanded) return;
    App.SaveFavExpanded(JSON.stringify([...favExpanded]))
      .catch(err => console.warn('保存收藏展开状态失败:', err));
  }, 200);
}
// 收集当前收藏树里仍存在的目录 rel，用于丢弃已删除/已改名目录的残留记录
function collectFavDirRels(nodes, out) {
  for (const n of (nodes || [])) {
    if (n && n.dir) { out.push(n.rel); collectFavDirRels(n.children, out); }
  }
  return out;
}

function switchSidebarTab(fav) {
  document.getElementById('tab-btn-tracks').classList.toggle('active', !fav);
  document.getElementById('tab-btn-favs').classList.toggle('active', fav);
  document.getElementById('tab-tracks').hidden = fav;
  document.getElementById('tab-favs').hidden = !fav;
  if (fav) refreshFavTree();
}
document.getElementById('tab-btn-tracks').addEventListener('click', () => switchSidebarTab(false));
document.getElementById('tab-btn-favs').addEventListener('click', () => switchSidebarTab(true));
document.getElementById('fav-refresh').addEventListener('click', () => refreshFavTree(true));
// 在系统文件管理器（访达/资源管理器）中打开收藏目录
document.getElementById('fav-open-dir').addEventListener('click', async () => {
  const App = window.go && window.go.main && window.go.main.App;
  if (!App || !App.OpenFavoritesDir) {
    setStatus('浏览器调试模式不支持（无 Go 绑定）', 'warn');
    return;
  }
  try {
    await App.OpenFavoritesDir();
  } catch (err) {
    setStatus('打开目录失败: ' + (err.message || err), 'warn');
  }
});

async function refreshFavTree(manual) {
  const treeEl = document.getElementById('fav-tree');
  if (!window.go || !window.go.main || !window.go.main.App || !window.go.main.App.FavoritesTree) {
    treeEl.innerHTML = '<div class="fav-empty">浏览器调试模式无收藏目录（无 Go 绑定）</div>';
    return;
  }
  try {
    const resp = JSON.parse(await window.go.main.App.FavoritesTree());
    favTree = resp;
    // 目录被删除/改名后，展开记录里的残留 rel 要丢掉（否则会一直留在会话缓存里）
    const liveRels = collectFavDirRels(resp.tree, []);
    let pruned = false;
    for (const rel of [...favExpanded]) {
      if (!liveRels.includes(rel)) { favExpanded.delete(rel); pruned = true; }
    }
    if (pruned) persistFavExpanded();
    const dirEl = document.getElementById('fav-dir');
    dirEl.textContent = resp.dir || '';
    dirEl.title = resp.dir || '';
    renderFavTree();
    if (resp.error) setStatus('收藏目录读取部分失败: ' + resp.error, 'warn');
    else if (manual) setStatus('收藏线路已刷新', 'ok');
  } catch (err) {
    treeEl.innerHTML = '<div class="fav-empty">收藏目录读取失败</div>';
    setStatus('收藏目录读取失败: ' + (err.message || err), 'warn');
  }
}

// ---------- 收藏文件内部拖动（HTML5 DnD） ----------
// ---------- 收藏文件内部移动（Pointer Events 鼠标拖动） ----------
// v1.2.0–v1.2.2 的 HTML5 DnD 在真实 WKWebView/WebView2 中 drop 不可靠触发，且原生侧会把
// 内部拖动误报为文件 drop。改用 Pointer Events 自行实现：pointerdown 记录起点 →
// pointermove 超阈值（6px）进入拖动（setPointerCapture + elementFromPoint 唯一高亮目标）→
// pointerup 落定移动。Pointer Events 不会触发 Wails 文件 drop，无需任何路由守卫。
let favPointerDrag = null; // {rel, row, startX, startY, dragging, pointerId}

function clearFavDropOver() {
  document.querySelectorAll('.fav-dir-row.drop-over, #fav-tree.drop-over').forEach(el => el.classList.remove('drop-over'));
}

function favPointerDown(ev, rel, row) {
  if (ev.button !== 0) return; // 仅左键
  if (ev.target.closest('button')) return; // 按钮点击不启动拖动
  ev.preventDefault(); // 防拖动选中文本
  favPointerDrag = { rel, row, startX: ev.clientX, startY: ev.clientY, dragging: false, pointerId: ev.pointerId };
}

document.addEventListener('pointermove', ev => {
  const d = favPointerDrag;
  if (!d || ev.pointerId !== d.pointerId) return;
  if (!d.dragging) {
    if (Math.hypot(ev.clientX - d.startX, ev.clientY - d.startY) < 6) return; // 阈值内视为点击
    d.dragging = true;
    try { d.row.setPointerCapture(d.pointerId); } catch (_) { /* 合成事件无真实指针 */ }
    d.row.classList.add('dragging');
    document.body.classList.add('fav-dragging'); // 拖动期间防文本选择
  }
  const el = document.elementFromPoint(ev.clientX, ev.clientY);
  clearFavDropOver();
  const dir = el && el.closest('[data-fav-dir]');
  if (dir) {
    dir.classList.add('drop-over');
  } else if (el && el.closest('#fav-tree')) {
    document.getElementById('fav-tree').classList.add('drop-over'); // 空白/非目录区=根目录
  }
});

function favPointerEnd(ev, doMove) {
  const d = favPointerDrag;
  if (!d || ev.pointerId !== d.pointerId) return;
  favPointerDrag = null;
  document.body.classList.remove('fav-dragging');
  if (d.dragging) {
    d.row.classList.remove('dragging');
    try { d.row.releasePointerCapture(d.pointerId); } catch (_) {}
    clearFavDropOver();
    if (!doMove) return;
    const el = document.elementFromPoint(ev.clientX, ev.clientY);
    const dir = el && el.closest('[data-fav-dir]');
    if (dir) {
      moveFavoriteFile(d.rel, dir.dataset.favDir);
    } else if (el && el.closest('#fav-tree')) {
      moveFavoriteFile(d.rel, ''); // 空白/非目录区域 → 根目录
    }
    // 落在收藏树之外：无操作
  }
}
document.addEventListener('pointerup', ev => favPointerEnd(ev, true));
document.addEventListener('pointercancel', ev => favPointerEnd(ev, false));
document.addEventListener('lostpointercapture', () => {
  // 捕获意外丢失（如系统中断）：保守清理，不移动
  if (favPointerDrag && favPointerDrag.dragging) {
    favPointerDrag.row.classList.remove('dragging');
    favPointerDrag = null;
    document.body.classList.remove('fav-dragging');
    clearFavDropOver();
  }
});

function renderFavTree() {
  const box = document.getElementById('fav-tree');
  box.innerHTML = '';
  if (!favTree || !favTree.tree) {
    box.innerHTML = '<div class="fav-empty">读取失败</div>';
    return;
  }
  if (!favTree.tree.length) {
    box.innerHTML = '<div class="fav-empty">收藏目录为空<br>在线路列表点 ☆ 收藏当前线路</div>';
    return;
  }
  const mkOp = (txt, title, fn) => {
    const b = document.createElement('button');
    b.type = 'button';
    b.className = 'fav-op';
    b.textContent = txt;
    b.title = title;
    b.addEventListener('click', ev => {
      ev.preventDefault();
      ev.stopPropagation();
      fn();
    });
    return b;
  };
  const walk = (nodes, depth) => {
    for (const n of nodes) {
      if (n.dir) {
        const row = document.createElement('div');
        row.className = 'fav-dir-row';
        row.dataset.favDir = n.rel; // 外部复制目标识别
        row.style.paddingLeft = (2 + depth * 14) + 'px';
        const open = favExpanded.has(n.rel);
        const arrow = document.createElement('span');
        arrow.className = 'fav-arrow';
        arrow.textContent = open ? '▼' : '▶';
        const nm = document.createElement('span');
        nm.className = 'fav-name';
        nm.textContent = n.name;
        nm.title = n.rel;
        const ops = document.createElement('span');
        ops.className = 'fav-ops';
        ops.appendChild(mkOp('＋', '新建子目录', () => openNewdirModal(n.rel)));
        ops.appendChild(mkOp('×', '删除目录（仅空目录）', () => deleteFavoriteDir(n.rel)));
        row.appendChild(arrow);
        row.appendChild(nm);
        row.appendChild(ops);
        row.addEventListener('click', () => {
          if (favExpanded.has(n.rel)) favExpanded.delete(n.rel); else favExpanded.add(n.rel);
          renderFavTree();
          persistFavExpanded();
        });
        box.appendChild(row);
        if (open && n.children) walk(n.children, depth + 1);
      } else {
        const row = document.createElement('div');
        row.className = 'fav-file-row';
        row.style.paddingLeft = (14 + depth * 14) + 'px';
        row.dataset.favFile = n.rel;
        // Pointer Events 内部移动（绕开 HTML5/native DnD）
        row.addEventListener('pointerdown', ev => favPointerDown(ev, n.rel, row));
        const nm = document.createElement('span');
        nm.className = 'fav-name';
        nm.textContent = n.name;
        nm.title = n.rel;
        const ops = document.createElement('span');
        ops.className = 'fav-ops';
        const load = mkOp('载入', '解析并加载到线路列表', () => loadFavoriteIntoMap(n.rel));
        load.className = 'fav-load';
        ops.appendChild(load);
        ops.appendChild(mkOp('×', '删除文件', () => deleteFavoriteFile(n.rel)));
        row.appendChild(nm);
        row.appendChild(ops);
        box.appendChild(row);
      }
    }
  };
  walk(favTree.tree, 0);
}

// 收藏文件点击「载入地图」才解析加载（复用 addTrackItems 全链路；记录来源供收藏状态判定）
async function loadFavoriteIntoMap(rel) {
  try {
    const raw = await window.go.main.App.LoadFavorite(rel);
    const r = addTrackItems([JSON.parse(raw)], { sourceFavorite: rel });
    if (r.okCount > 0) setStatus('已从收藏载入: ' + rel, 'ok');
  } catch (err) {
    setStatus('收藏载入失败: ' + (err.message || err), 'warn');
  }
}

// ---------- 收藏目录管理：新建 / 移动 / 删除 ----------
// 收藏文件内部移动（HTML5 DnD 目标目录；同目录无操作，冲突取消不覆盖）
async function moveFavoriteFile(rel, destDir) {
  // 前端同目录短路（避免无意义报错）
  const parent = rel.includes('/') ? rel.slice(0, rel.lastIndexOf('/')) : '';
  if (parent === destDir) return;
  try {
    const newRel = await window.go.main.App.MoveFavEntry(rel, destDir);
    // 已载入组同步新路径，保持已收藏状态
    for (const g of groups) {
      if (g.sourceFavorite === rel) g.sourceFavorite = newRel;
      if (g.favoritePath === rel) g.favoritePath = newRel;
    }
    setStatus(`已移动: ${rel} → ${newRel}`, 'ok');
    renderSidebar();
    refreshFavTree();
  } catch (err) {
    setStatus('移动失败: ' + (err.message || err), 'warn');
  }
}

// 删除二次确认（显示完整相对路径）
let favConfirmAction = null;
function askFavConfirm(text, action) {
  favConfirmAction = action;
  document.getElementById('fav-confirm-text').textContent = text;
  document.getElementById('fav-confirm-modal').hidden = false;
}
document.getElementById('fav-confirm-ok').addEventListener('click', async () => {
  document.getElementById('fav-confirm-modal').hidden = true;
  const fn = favConfirmAction;
  favConfirmAction = null;
  if (fn) await fn();
});
document.getElementById('fav-confirm-cancel').addEventListener('click', () => {
  favConfirmAction = null;
  document.getElementById('fav-confirm-modal').hidden = true;
});

function deleteFavoriteFile(rel) {
  askFavConfirm(`删除收藏文件？\n${rel}\n（已载入地图的条目不卸载，仅清除其收藏标记）`, async () => {
    try {
      await window.go.main.App.DeleteFavFile(rel);
      // 地图条目不卸载，清组的来源/收藏路径，恢复 ☆ 可收藏
      for (const g of groups) {
        if (g.sourceFavorite === rel) g.sourceFavorite = null;
        if (g.favoritePath === rel) g.favoritePath = null;
      }
      setStatus('已删除: ' + rel, 'ok');
      renderSidebar();
      refreshFavTree();
    } catch (err) {
      setStatus('删除失败: ' + (err.message || err), 'warn');
    }
  });
}

function deleteFavoriteDir(rel) {
  askFavConfirm(`删除收藏目录（仅空目录可删，不递归）？\n${rel}`, async () => {
    try {
      await window.go.main.App.DeleteFavDir(rel);
      favExpanded.delete(rel);
      persistFavExpanded();
      setStatus('已删除目录: ' + rel, 'ok');
      refreshFavTree();
    } catch (err) {
      setStatus('删除失败: ' + (err.message || err), 'warn');
    }
  });
}

// 新建目录弹窗（校验在 Go 端终审，前端先做基本校验即时反馈）
let favNewdirParent = '';
function openNewdirModal(parentRel) {
  favNewdirParent = parentRel;
  document.getElementById('fav-newdir-title').textContent =
    parentRel ? `新建子目录：${parentRel}` : '新建目录（收藏根目录）';
  document.getElementById('fav-newdir-name').value = '';
  document.getElementById('fav-newdir-warn').hidden = true;
  document.getElementById('fav-newdir-modal').hidden = false;
  setTimeout(() => document.getElementById('fav-newdir-name').focus(), 50);
}
document.getElementById('fav-newdir-cancel').addEventListener('click', () => {
  document.getElementById('fav-newdir-modal').hidden = true;
});
document.getElementById('fav-newdir-ok').addEventListener('click', async () => {
  const warnEl = document.getElementById('fav-newdir-warn');
  const showWarn = t => { warnEl.textContent = t; warnEl.hidden = false; };
  const name = document.getElementById('fav-newdir-name').value.trim();
  if (!name) { showWarn('目录名不能为空'); return; }
  if (name.includes('..')) { showWarn('目录名不能包含 ..'); return; }
  if (/[/\\]/.test(name)) { showWarn('目录名不能包含 / 或 \\'); return; }
  if (/[*?"<>|\r\n\t]/.test(name)) { showWarn('目录名含非法字符（* ? " < > | 或控制字符）'); return; }
  if (!window.go || !window.go.main || !window.go.main.App) { showWarn('无 Go 绑定'); return; }
  try {
    await window.go.main.App.CreateFavDir(favNewdirParent, name);
    document.getElementById('fav-newdir-modal').hidden = true;
    if (favNewdirParent) { favExpanded.add(favNewdirParent); persistFavExpanded(); } // 创建后展开父目录（新建的子目录本身保持折叠）
    setStatus('已创建目录: ' + name, 'ok');
    refreshFavTree();
  } catch (err) {
    showWarn(err.message || String(err));
  }
});
// 工具栏「＋目录」= 根目录新建
document.getElementById('fav-newdir').addEventListener('click', () => openNewdirModal(''));
// 输入框回车等同创建
document.getElementById('fav-newdir-name').addEventListener('keydown', ev => {
  if (ev.key === 'Enter') document.getElementById('fav-newdir-ok').click();
});

// ---------- 收藏（线路列表条目 ☆） ----------
let favEntryId = null;

function openFavModal(groupId) {
  const g = groups.find(x => x.id === groupId);
  if (!g) return;
  favEntryId = groupId; // 复用状态变量（现为 groupId）
  document.getElementById('fav-modal-title').textContent = '收藏文件：' + g.name;
  const list = document.getElementById('fav-loc-list');
  list.innerHTML = '';
  const mkLoc = (label, rel) => {
    const b = document.createElement('button');
    b.className = 'fav-loc';
    b.textContent = label;
    b.addEventListener('click', () => saveFavorite(groupId, rel));
    list.appendChild(b);
  };
  mkLoc('（收藏根目录）', '');
  const walk = (nodes, prefix) => {
    for (const n of nodes || []) {
      if (!n.dir) continue;
      mkLoc(prefix + n.name, n.rel);
      if (n.children) walk(n.children, prefix + n.name + ' / ');
    }
  };
  walk(favTree && favTree.tree, '');
  document.getElementById('fav-modal').hidden = false;
}
document.getElementById('fav-cancel').addEventListener('click', () => {
  favEntryId = null;
  document.getElementById('fav-modal').hidden = true;
});

// 文件级收藏：复制完整原始 KML/GPX（保持格式、全部线段与点位），不是子 entry 序列化。
// 图钉缓存组用缓存原始文件，文件名仍用原始名。
async function saveFavorite(groupId, relDir) {
  const g = groups.find(x => x.id === groupId);
  if (!g) return;
  const src = g.pinCache || g.sourcePath;
  if (!src) {
    setStatus('该文件没有原始文件来源，无法收藏', 'warn');
    return;
  }
  try {
    const rel = await window.go.main.App.SaveFavoriteFile(src, g.name, relDir);
    g.favoritePath = rel; // 真实保存路径标记（不靠同名模糊判断）
    favEntryId = null;
    document.getElementById('fav-modal').hidden = true;
    setStatus('已收藏到 ' + rel, 'ok');
    renderSidebar();
    refreshFavTree();
  } catch (err) {
    setStatus('收藏失败: ' + (err.message || err), 'warn');
  }
}

// ---------- 会话缓存（v1.11.0，原图钉泛化）：全量恢复，图钉=清除保护标记 ----------
function pinChildrenConfig(g) {
  return groupEntries(g).map(e => ({
    key: e.childKey,
    name: e.isMarker ? '' : childDisplayName(e), // 重命名持久化（空=用文件原名）
    style: e.style,
    visible: e.visible,
  }));
}

// group 加入线路列表时：复制原始文件到会话缓存并登记 manifest（全量恢复的基础）。
// 恢复出来的组（pinCache）不重复缓存。
function cacheSessionGroup(g) {
  if (!g || g.pinCache || !g.sourcePath) return;
  if (!window.go || !window.go.main || !window.go.main.App || !window.go.main.App.SessionCacheGroup) return;
  window.go.main.App.SessionCacheGroup(g.sourcePath, g.name, g.identity || g.sourcePath,
    JSON.stringify(pinChildrenConfig(g)), g.pinned, g.collapsed)
    .then(() => { g.cached = true; })
    .catch(err => setStatus('会话缓存失败: ' + (err.message || err), 'warn'));
}

// 子线 style/visible 或组折叠状态变化：同步已缓存组的配置（保存失败状态提示）
function syncSessionGroup(g) {
  if (!g || !g.cached) return;
  if (!window.go || !window.go.main || !window.go.main.App || !window.go.main.App.SessionUpdateGroup) return;
  window.go.main.App.SessionUpdateGroup(g.identity || g.sourcePath,
    JSON.stringify(pinChildrenConfig(g)), g.collapsed)
    .catch(err => setStatus('会话缓存保存失败: ' + (err.message || err), 'warn'));
}

// 组从线路列表移除（空组/清除线路）：删除 manifest 记录与缓存文件；
// 同身份还有其他组（同一文件被加载多次）时保留缓存，只同步剩余组配置
function removeSessionGroup(g) {
  if (!g || !g.cached) return;
  const identity = g.identity || g.sourcePath;
  const shared = groups.some(x => x.id !== g.id && (x.identity || x.sourcePath) === identity && x.cached);
  if (shared) return;
  if (!window.go || !window.go.main || !window.go.main.App || !window.go.main.App.SessionRemoveGroup) return;
  window.go.main.App.SessionRemoveGroup(identity)
    .catch(err => setStatus('会话缓存删除失败: ' + (err.message || err), 'warn'));
}

// 图钉：只切换 manifest 的 pinned 标志（清除线路的保护标记；恢复与否不再由它决定）
async function togglePinGroup(g) {
  if (!window.go || !window.go.main || !window.go.main.App) return;
  const target = !g.pinned;
  try {
    if (window.go.main.App.SessionSetPinned) {
      await window.go.main.App.SessionSetPinned(g.identity || g.sourcePath, target);
    }
    g.pinned = target;
    setStatus(target
      ? '已图钉（「清除线路」时保留该文件）: ' + g.name
      : '已取消图钉（「清除线路」时将被清除，当前条目不卸载）: ' + g.name, 'ok');
  } catch (err) {
    setStatus('图钉失败: ' + (err.message || err), 'warn');
  }
  renderSidebar();
}

// 收藏目录变更后按新目录重新判定收藏状态（文件不存在则清除标记）
function rejudgeFavorites() {
  const files = new Set();
  const walk = nodes => {
    for (const n of nodes || []) {
      if (n.dir) walk(n.children);
      else files.add(n.rel);
    }
  };
  walk(favTree && favTree.tree);
  let changed = false;
  for (const g of groups) {
    if (g.favoritePath && !files.has(g.favoritePath)) {
      g.favoritePath = null;
      changed = true;
    }
    if (g.sourceFavorite && !files.has(g.sourceFavorite)) {
      g.sourceFavorite = null;
      changed = true;
    }
  }
  if (changed) renderSidebar();
}

// ---------- fitBounds ----------
function fitToData() {
  const bounds = new maplibregl.LngLatBounds();
  let has = false;
  const extend = (c) => { bounds.extend([c[0], c[1]]); has = true; };
  for (const e of entries) {
    for (const f of e.fc.features) {
      const g = f.geometry || {};
      const walk = (coords, depth) => {
        if (depth === 0) extend(coords);
        else for (const c of coords) walk(c, depth - 1);
      };
      if (g.type === 'Point') walk(g.coordinates, 0);
      else if (g.type === 'MultiPoint' || g.type === 'LineString') walk(g.coordinates, 1);
      else if (g.type === 'MultiLineString' || g.type === 'Polygon') walk(g.coordinates, 2);
      else if (g.type === 'MultiPolygon') walk(g.coordinates, 3);
    }
  }
  if (has) map.fitBounds(bounds, { padding: 60, maxZoom: 15, duration: 600 });
}

// ---------- 文件加载 ----------
function wailsCall(method) {
  if (window.go && window.go.main && window.go.main.App &&
    typeof window.go.main.App[method] === 'function') {
    return window.go.main.App[method]();
  }
  return null; // 纯浏览器调试时无绑定
}

// 打开/拖拽/收藏载入/图钉恢复共用：把 [{name, geojson, sourcePath?} | {name, error}] 追加为文件分组。
// 追加不去重（重复主动加载同文件仍可创建不同组），多轨迹文件仍拆分 N+1；
// select=true 时默认选中本次第一条有效轨迹（fitBounds+详情面板）；
// 解析失败状态栏逐项提示；无有效文件不改动当前选中。
// opts: {select, sourceFavorite}；返回 {okCount, failCount, selected, added, groups}
function addTrackItems(items, opts) {
  opts = opts || {};
  const select = opts.select !== false;
  let firstAdded = null;
  let okCount = 0, failCount = 0;
  const added = [];
  const addedGroups = [];
  for (const it of items) {
    if (it.error) {
      failCount++;
      setStatus(`解析失败: ${it.name}: ${it.error}`, 'warn');
      continue;
    }
    // 两步路等远程照片下载失败汇总（静默降级：该点不带 photo）
    if (it.photoDownloadFails > 0) {
      setStatus(`${it.name}: ${it.photoDownloadFails} 张远程照片下载失败（点位正常导入，无照片）`, 'warn');
    }
    const r = addFileGroup(it.name, it.geojson, {
      sourcePath: it.sourcePath || null,
      identity: it.sourcePath || null,
      sourceFavorite: opts.sourceFavorite || null,
      pinCache: it.pinCache || null,
    });
    if (r && r.children.length) {
      okCount++;
      added.push(...r.children);
      addedGroups.push(r.group);
      if (!firstAdded) firstAdded = r.children[0];
      cacheSessionGroup(r.group); // v1.11.0：加入列表即缓存（恢复组内部跳过）
    }
  }
  if (select && firstAdded) toggleSelect(firstAdded.id);
  return { okCount, failCount, selected: select && !!firstAdded, added, groups: addedGroups };
}

async function openViaDialog() {
  const p = wailsCall('OpenTrackFiles');
  if (p) {
    const raw = await p;
    addTrackItems(JSON.parse(raw || '[]'));
    return;
  }
  document.getElementById('file-input').click();
}

// 浏览器回退路径（无 Wails 绑定）：仅提示，不内置解析器
document.getElementById('file-input').addEventListener('change', async (ev) => {
  const files = ev.target.files;
  ev.target.value = '';
  if (!files || files.length === 0) return;
  setStatus('浏览器模式不支持解析轨迹文件，请使用桌面应用打开', 'warn');
});

document.getElementById('btn-open').addEventListener('click', () => {
  openViaDialog().catch(e => setStatus('打开失败: ' + (e.message || e), 'warn'));
});

// ---------- 侧栏拖拽加载（仅左侧轨迹列表区域接收，经 --wails-drop-target 限定） ----------
// 显式清除 Wails 拖放高亮（原生 drop 后偶发残留；不影响轨迹条目的 selected 选中样式）
function clearDropTargetActive() {
  document.querySelectorAll('.wails-drop-target-active').forEach(el => {
    el.classList.remove('wails-drop-target-active');
  });
}
// 唯一 OnFileDrop 路由：落点在收藏树 → 外部复制入收藏；在线路列表 → 原加载；其他区域不处理
function handleFileDrop(x, y, paths) {
  if (!paths || !paths.length) return;
  // 防御性过滤 Wails 伪路径：外部文件正常返回绝对路径，占位 "." 等相对/空路径永不送复制/加载
  paths = paths.filter(p => typeof p === 'string' &&
    (p.startsWith('/') || /^[A-Za-z]:[\/\\]/.test(p) || p.startsWith('\\\\')));
  if (!paths.length) return;
  if (!window.go || !window.go.main || !window.go.main.App) return;
  const el = document.elementFromPoint(x, y);
  const dirRow = el && el.closest('[data-fav-dir]');
  const inFavTree = el && el.closest('#fav-tree');
  if (dirRow || inFavTree) {
    // 外部复制（C）：目录行→该目录；收藏树其他位置→根目录
    const dest = dirRow ? dirRow.dataset.favDir : '';
    window.go.main.App.CopyIntoFavorites(JSON.stringify(paths), dest).then(raw => {
      const r = JSON.parse(raw || '{}');
      const errs = (r.items || []).filter(i => i.error);
      const destLabel = dest ? `「${dest}」` : '收藏根目录';
      if (r.ok > 0) {
        setStatus(`已复制 ${r.ok} 个文件到${destLabel}${errs.length ? `，${errs.length} 个失败` : ''}`,
          errs.length ? 'warn' : 'ok');
      } else {
        setStatus('收藏复制失败：' + (errs.length ? errs.map(i => `${i.name}：${i.error}`).join('；') : '没有可用文件'), 'warn');
      }
      refreshFavTree();
    }).catch(err => setStatus('收藏复制失败: ' + (err.message || err), 'warn'))
      .finally(clearDropTargetActive);
    return;
  }
  // 线路 tab：原拖放加载
  window.go.main.App.LoadTrackPaths(JSON.stringify(paths)).then(raw => {
    const r = addTrackItems(JSON.parse(raw || '[]'));
    if (r.okCount > 0) {
      setStatus(`拖放加载 ${r.okCount} 个轨迹文件${r.failCount ? `，${r.failCount} 个失败` : ''}`,
        r.failCount ? 'warn' : 'ok');
    } else {
      setStatus(`拖放加载失败：没有可用的轨迹文件${r.failCount ? `（${r.failCount} 个被拒绝）` : ''}`, 'warn');
    }
  }).catch(err => setStatus('拖放加载失败: ' + (err.message || err), 'warn'))
    .finally(clearDropTargetActive);
}
if (window.runtime && typeof window.runtime.OnFileDrop === 'function') {
  window.runtime.OnFileDrop((x, y, paths) => {
    clearDropTargetActive(); // drop 开始即清，避免异步加载期间残留
    handleFileDrop(x, y, paths);
  }, true);
}

document.getElementById('btn-clear').addEventListener('click', clearUnpinnedGroups);
mapSelect.addEventListener('change', () => {
  applyBase(mapSelect.value);
  if (window.go && window.go.main && window.go.main.App) {
    window.go.main.App.SetLastMap(mapSelect.value).catch(() => {});
  }
});

// 标记点位名称显示方式（智能显示/不显示/强制全显示）：切换立即在地图生效
document.getElementById('point-labels').addEventListener('change', (ev) => {
  pointLabelMode = ev.target.value;
  applyLabelOverlap(map);
});

// 线路重叠偏移开关（状态持久化到配置）
document.getElementById('overlap-offset').addEventListener('change', (ev) => {
  overlapEnabled = ev.target.checked;
  if (appConfig && appConfig.ui) appConfig.ui.overlapOffset = overlapEnabled; // 防设置保存回写旧值
  overlapParamsChanged();
  if (window.go && window.go.main && window.go.main.App && appConfig) {
    const c = JSON.parse(JSON.stringify(appConfig));
    c.ui.overlapOffset = overlapEnabled;
    window.go.main.App.SaveConfig(JSON.stringify(c)).catch(() => {});
  }
});

// ---------- 地图列表 ----------
function populateMapSelect() {
  mapSelect.innerHTML = '';
  // 固定「无地图」选项（始终存在，不参与可用性检查）
  const noneOpt = document.createElement('option');
  noneOpt.value = 'none';
  noneOpt.textContent = '无地图';
  mapSelect.appendChild(noneOpt);
  if (mapsList.length === 0) {
    return;
  }
  mapSelect.disabled = false;
  const groups = [['local', '本地地图'], ['online', '在线地图']];
  for (const [gid, label] of groups) {
    const items = mapsList.filter(m => (m.group || 'local') === gid);
    if (!items.length) continue;
    const og = document.createElement('optgroup');
    og.label = label;
    for (const m of items) {
      const opt = document.createElement('option');
      opt.value = m.id;
      const fullName = m.name || m.id;
      // 显示名去掉中英文括号及其内容，完整名放 title
      opt.textContent = fullName.replace(/[(（].*$/, '').trim() || fullName;
      opt.title = m.description ? `${fullName} — ${m.description}` : fullName;
      og.appendChild(opt);
    }
    mapSelect.appendChild(og);
  }
}

// ---------- 启动 ----------
(async function init() {
  // 诊断信息 + 版本号 + 瓦片服务地址
  try {
    const cfgP = wailsCall('GetConfig');
    if (cfgP) {
      const cfg = JSON.parse(await cfgP);
      console.log('config:', cfg);
      // 顶栏不再显示软件名/版本（窗口标题已有）；版本仅进 console
      if (cfg.version) { appVersion = String(cfg.version); console.log('version:', cfg.version); }
      if (cfg.tileBase) tileBase = cfg.tileBase;
      if (cfg.defaults) {
        appDefaults = cfg.defaults;
        // UI 默认值
        if (appDefaults.pointLabels) {
          pointLabelMode = appDefaults.pointLabels;
          document.getElementById('point-labels').value = pointLabelMode;
        }
        if (appDefaults.exportZoom) exportZoomInput.value = appDefaults.exportZoom;
        // 收藏目录树展开状态（上次退出时的快照；未记录的目录默认折叠）
        if (Array.isArray(appDefaults.favExpanded)) {
          favExpanded.clear();
          appDefaults.favExpanded.forEach(rel => { if (typeof rel === 'string' && rel) favExpanded.add(rel); });
        }
        if (appDefaults.exportPadKm !== undefined) {
          document.getElementById('export-pad-x').value = appDefaults.exportPadKm;
          document.getElementById('export-pad-y').value = appDefaults.exportPadKm;
        }
      }
      appConfig = cfg.config || null;
      if (appConfig && appConfig.ui && appConfig.ui.checkUpdates !== false) checkForUpdates(false);
      appConfigPath = cfg.configPath || ''; // 配置文件路径（设置弹窗展示，便于排查保存问题）
      appSessionPath = cfg.sessionPath || ''; // 会话缓存路径（视图/底图/窗口尺寸）
      // 照片缩略图开关（缺省=开启，兼容旧配置无此键）
      photoThumbsEnabled = !!(appConfig && appConfig.ui) ? appConfig.ui.photoThumbs !== false : true;
      // 点位类型图标开关（缺省=关闭，兼容旧配置无此键）
      pointIconStyleEnabled = !!(appConfig && appConfig.points && appConfig.points.iconStyle);
      // 图标大小/透明度（缺省=原始大小/不透明，兼容旧配置无此键）
      if (appConfig && appConfig.points) {
        ptypeIconSize = clampNum(appConfig.points.iconSize, 0.5, 2, 1);
        ptypeIconOpacity = clampNum(appConfig.points.iconOpacity, 0.1, 1, 1);
      }
      // 配置在首轮渲染之后才拿到：开关为开时补一次刷新，否则启动时不会出现类型图标
      if (pointIconStyleEnabled) { try { refreshData(map); } catch (_) {} }
      // 重叠偏移：读取持久化状态（开关/方向/距离）
      if (appConfig && appConfig.ui) {
        overlapEnabled = !!appConfig.ui.overlapOffset;
        if (appConfig.ui.overlapDirection) overlapDirection = appConfig.ui.overlapDirection;
        if (appConfig.ui.overlapPx > 0) overlapPx = appConfig.ui.overlapPx;
        document.getElementById('overlap-offset').checked = overlapEnabled;
      }
      if (appConfig && appConfig.analysis && appConfig.analysis.applyScope) {
        applyScope = appConfig.analysis.applyScope;
        if (!['never', 'dem', 'original', 'always'].includes(applyScope)) applyScope = 'dem';
      }
      cfgFirstRun = !!cfg.firstRun;
      cfgLastMap = cfg.lastMap || '';
      applyOpacities();
      if (!cfg.hasDEM) console.warn('本地 DEM mbtiles 缺失，山地阴影将尝试 Martin:', cfg.martinDem);
    }
  } catch (e) { /* 忽略 */ }

  // 地图列表：仅来自 ListMaps() 扫描结果，无任何内置默认项
  let scanned = [];
  try {
    const p = wailsCall('ListMaps');
    if (p) scanned = JSON.parse(await p) || [];
  } catch (e) {
    console.warn('ListMaps 失败:', e);
  }

  // 地图列表：本地源快速验证；在线源先列入、后台异步探测
  let removed = 0;
  const removedNames = [];
  for (const m of scanned) {
    if (m.group === 'online') continue;
    try {
      await fetchStyle(styleURL(m.id));
      mapsList.push(m);
    } catch (e) {
      console.warn(`地图 ${m.id} 不可加载，已从列表移除:`, e);
      removed++;
      removedNames.push(m.name || m.id);
    }
  }
  mapsList.push(...scanned.filter(m => m.group === 'online'));
  populateMapSelect();

  // 启动底图策略：首次启动（新建配置）→ 无地图；否则上次使用的底图立即渲染
  const firstRun = cfgFirstRun;
  let initial = 'none';
  if (!firstRun) {
    const last = cfgLastMap || (appDefaults && appDefaults.map);
    if (last === 'none') initial = 'none';
    else if (last && mapsList.some(m => m.id === last)) initial = last;
    else if (mapsList.length) initial = mapsList[0].id;
  }
  mapSelect.value = initial;
  applyBase(initial);

  // 在线源后台异步可用性检查（不阻塞启动渲染）
  (async () => {
    const bad = [];
    for (const m of mapsList.filter(x => x.group === 'online')) {
      try {
        const srcId = m.id.replace('online:', '');
        const resp = await fetchWithTimeout(`${tileBase}/online/${srcId}/2/1/1?probe=1`, 20000);
        if (!resp.ok) throw new Error('HTTP ' + resp.status);
      } catch (e) {
        bad.push(m.name || m.id);
        mapsList = mapsList.filter(x => x.id !== m.id);
      }
    }
    if (bad.length) {
      populateMapSelect();
      if (currentMapId !== 'none') mapSelect.value = currentMapId;
      else mapSelect.value = 'none';
      setStatus(`以下在线地图不可达已隐藏：${bad.join('、')}`, 'warn');
    }
  })();

  // 启动轨迹来源只保留会话缓存全量恢复（v1.12.0 起不再扫描数据目录预载轨迹；
  // 缓存自包含，原文件删除/移动也可恢复；损坏单组警告并跳过）
  try {
    const rp = wailsCall('LoadSession') || wailsCall('LoadPins');
    if (rp) {
      const resp = JSON.parse(await rp);
      for (const p of resp.pins || []) {
        if (p.error) {
          setStatus(`会话恢复失败（已跳过）: ${p.originalName}: ${p.error}`, 'warn');
          continue;
        }
        const r = addTrackItems([p.item], { select: false }); // 恢复不自动选详情
        if (r.groups.length) {
          const g = r.groups[r.groups.length - 1];
          g.pinned = !!p.pinned;         // 图钉=清除线路保护标记
          g.collapsed = !!p.collapsed;   // 展开折叠状态恢复
          g.cached = true;
          g.identity = p.identity;
          g.pinCache = p.item.pinCache || null;
          // 应用子线 style/visible（按 childKey 匹配，不恢复详情/分析勾选/计算状态）
          const cfgByKey = {};
          (p.children || []).forEach((c, i) => { cfgByKey[c.key] = c; });
          const savedOrder = new Map((p.children || []).map((c, i) => [c.key, i]));
          g.childIds.sort((a, b) => {
            const ea = entries.find(e => e.id === a), eb = entries.find(e => e.id === b);
            const ia = savedOrder.has(ea && ea.childKey) ? savedOrder.get(ea.childKey) : Number.MAX_SAFE_INTEGER;
            const ib = savedOrder.has(eb && eb.childKey) ? savedOrder.get(eb.childKey) : Number.MAX_SAFE_INTEGER;
            return ia - ib;
          });
          for (const e of groupEntries(g)) {
            const cfg = cfgByKey[e.childKey];
            if (!cfg) continue;
            if (cfg.style) e.style = cfg.style;
            if (cfg.visible === false) e.visible = false;
            if (cfg.name) applyEntryName(e, cfg.name, false); // 用户重命名还原（不回写 manifest）
          }
          // 点位覆盖层（v1.14.2 编辑结果持久化）：替换所有子项 fc 的 Point
          // features（hidden/photo/tracks 随之还原）；单线路仅对旧缓存里缺失 tracks 的点位
          // 补跑 50m 推导，显式 tracks:[] 不覆盖，避免无名单线恢复后再次丢失全部归属。
          if (Array.isArray(p.points)) {
            for (const e of groupEntries(g)) {
              e.fc = {
                type: 'FeatureCollection',
                features: e.fc.features.filter(f => (f.geometry || {}).type !== 'Point')
                  .concat(JSON.parse(JSON.stringify(p.points))),
              };
              const cachedLines = e.fc.features.filter(f =>
                ['LineString', 'MultiLineString'].includes((f.geometry || {}).type));
              if (cachedLines.length === 1) {
                deriveSingleLinePointAttribution(e.fc, cachedLines[0], e.name);
              }
            }
          }
        }
      }
      if ((resp.pins || []).length) {
        renderSidebar();
        refreshData(map);
        refreshStatus();
      }
    }
  } catch (e) {
    setStatus('会话恢复失败: ' + (e.message || e), 'warn');
  }
  renderSidebar();
  refreshStatus();
  refreshFavTree(); // 启动读取收藏目录（只列文件不加载）
  // 视图记忆最后恢复（非首次启动）
  if (!firstRun && appDefaults && appDefaults.view && appDefaults.view.zoom > 0) {
    map.jumpTo({ center: [appDefaults.view.lng, appDefaults.view.lat], zoom: appDefaults.view.zoom });
  }
  if (window.__mapsRemovedNote) setStatus(window.__mapsRemovedNote, 'warn');
})();

// ==================== 导出大层级轨迹图 ====================
// 方案：隐藏离屏 MapLibre 实例按目标层级分块渲染（1024 核心 + 四向 128 重叠），
// 逐块发 Go 端拼接为整幅 PNG，不受屏幕与 WebGL 画布上限限制。
const EXPORT_STEP = 1024;
const EXPORT_OVERLAP = 128;
const EXPORT_VIEW = EXPORT_STEP + 2 * EXPORT_OVERLAP; // 1280
const EXPORT_MAX_SIDE = 32767;
const EXPORT_MAX_PIXELS = 200000000;

let exportState = null; // {cancelled: bool}

// Web Mercator 像素换算（worldSize = 512 * 2^z）
function lngLatToWorld(lng, lat, ws) {
  const x = (lng + 180) / 360 * ws;
  const s = Math.sin(lat * Math.PI / 180);
  const y = (0.5 - Math.log((1 + s) / (1 - s)) / (4 * Math.PI)) * ws;
  return [x, y];
}
function worldToLngLat(x, y, ws) {
  const lng = x / ws * 360 - 180;
  const n = Math.PI - 2 * Math.PI * y / ws;
  const lat = 180 / Math.PI * Math.atan(0.5 * (Math.exp(n) - Math.exp(-n)));
  return [lng, lat];
}

// 可见条目的经纬度外接框；无可见数据返回 null
function visibleBBoxLngLat() {
  let minLng = Infinity, minLat = Infinity, maxLng = -Infinity, maxLat = -Infinity;
  const extend = (c) => {
    minLng = Math.min(minLng, c[0]); maxLng = Math.max(maxLng, c[0]);
    minLat = Math.min(minLat, c[1]); maxLat = Math.max(maxLat, c[1]);
  };
  for (const e of entries) {
    if (!e.visible) continue;
    for (const f of e.fc.features) {
      const g = f.geometry || {};
      const walk = (coords, depth) => {
        if (depth === 0) extend(coords);
        else for (const c of coords) walk(c, depth - 1);
      };
      if (g.type === 'Point') walk(g.coordinates, 0);
      else if (g.type === 'MultiPoint' || g.type === 'LineString') walk(g.coordinates, 1);
      else if (g.type === 'MultiLineString' || g.type === 'Polygon') walk(g.coordinates, 2);
      else if (g.type === 'MultiPolygon') walk(g.coordinates, 3);
    }
  }
  if (!isFinite(minLng)) return null;
  return [minLng, minLat, maxLng, maxLat];
}

// 导出计划：像素范围 + 分块网格
// padXKm/padYKm：bbox 向左右（经度）/上下（纬度）各扩展的公里数
function computeExportPlan(zoom, padXKm, padYKm) {
  const bbox = visibleBBoxLngLat();
  if (!bbox) return null;
  const centerLat = (bbox[1] + bbox[3]) / 2;
  const dLat = padYKm / 111.32;
  const dLng = padXKm / (111.32 * Math.cos(centerLat * Math.PI / 180));
  const ws = 512 * Math.pow(2, zoom);
  const [ax, ay] = lngLatToWorld(bbox[0] - dLng, bbox[3] + dLat, ws); // 西北角（y 小）
  const [bx, by] = lngLatToWorld(bbox[2] + dLng, bbox[1] - dLat, ws);
  const px0 = Math.floor(Math.min(ax, bx));
  const py0 = Math.floor(Math.min(ay, by));
  const px1 = Math.ceil(Math.max(ax, bx));
  const py1 = Math.ceil(Math.max(ay, by));
  const w = px1 - px0, h = py1 - py0;
  const cols = Math.ceil(w / EXPORT_STEP), rows = Math.ceil(h / EXPORT_STEP);
  return { zoom, ws, px0, py0, w, h, cols, rows, total: cols * rows };
}

function planError(plan) {
  if (!plan) return '没有可见轨迹可导出';
  if (plan.w > EXPORT_MAX_SIDE || plan.h > EXPORT_MAX_SIDE) {
    return `边长超限（${plan.w}×${plan.h}，上限 ${EXPORT_MAX_SIDE}）`;
  }
  if (plan.w * plan.h > EXPORT_MAX_PIXELS) {
    return `总像素超限（${(plan.w * plan.h / 1e6).toFixed(0)} 百万像素，上限 200 百万）`;
  }
  return null;
}

// 裁掉重叠边：从 1280×1280 渲染图中取出核心区域
function cropChunk(dataURL, w, h) {
  return new Promise((resolve, reject) => {
    const img = new Image();
    img.onload = () => {
      const c = document.createElement('canvas');
      c.width = w; c.height = h;
      c.getContext('2d').drawImage(img, EXPORT_OVERLAP, EXPORT_OVERLAP, w, h, 0, 0, w, h);
      resolve(c.toDataURL('image/png'));
    };
    img.onerror = () => reject(new Error('块图像解码失败'));
    img.src = dataURL;
  });
}

function waitIdle(m, timeoutMs) {
  return new Promise(resolve => {
    const timer = setTimeout(() => resolve(false), timeoutMs);
    m.once('idle', () => { clearTimeout(timer); resolve(true); });
  });
}
function onceEvent(m, ev) {
  return new Promise(resolve => m.once(ev, resolve));
}

// ---------- 导出图例（GPXSee 风格） ----------
// 图例条目：可见的线段子项（标记点位不占图例），地图悬浮图例与导出图共用同一来源
function legendLineItems() {
  const items = [];
  for (const e of orderedEntries()) {
    if (!e.visible || e.isMarker) continue;
    const name = childDisplayName(e) || e.name || '';
    items.push({ name, color: e.style.color || e.color || '#ff5722' });
  }
  return items;
}

const LEGEND_MAX_ITEMS = 24;

// ---------- 地图悬浮图例（v0.36.0） ----------
// 与导出图例同源的色块+线段名清单，悬浮在地图右上角（DOM 覆盖层，不进导出图）。
// 图例固定在右上角顶部；右上角同时是详情面板的位置——图例可见时，
// 详情面板堆叠整体下移让位给图例（v0.36.2：此前是图例在面板之下，方向反了）。
// 数据随 renderSidebar 刷新（加载/显隐/样式/改名），位置随 renderInfoPanels 刷新。
let showMapLegend = true;
function renderMapLegend() {
  const el = document.getElementById('map-legend');
  if (!el) return;
  const panels = document.getElementById('info-panels');
  const items = legendLineItems();
  if (!showMapLegend || !items.length) {
    el.hidden = true;
    el.innerHTML = '';
    if (panels) panels.style.top = ''; // 图例隐藏时面板回到顶部
    return;
  }
  const shown = items.slice(0, LEGEND_MAX_ITEMS);
  const more = items.length - shown.length;
  el.innerHTML = '';
  for (const it of shown) {
    const row = document.createElement('div');
    row.className = 'map-legend-row';
    const sw = document.createElement('span');
    sw.className = 'map-legend-sw';
    sw.style.background = it.color;
    const nm = document.createElement('span');
    nm.className = 'map-legend-name';
    nm.textContent = it.name;
    nm.title = it.name;
    row.appendChild(sw);
    row.appendChild(nm);
    el.appendChild(row);
  }
  if (more > 0) {
    const row = document.createElement('div');
    row.className = 'map-legend-row map-legend-more';
    row.textContent = `… 另有 ${more} 条`;
    el.appendChild(row);
  }
  el.hidden = false;
  // 详情面板整体下移到图例之下（先显示图例再量高度）
  if (panels) {
    const lh = el.getBoundingClientRect().height;
    panels.style.top = (10 + lh + 8) + 'px';
  }
}

document.getElementById('show-legend').addEventListener('change', (ev) => {
  showMapLegend = ev.target.checked;
  renderMapLegend();
});

// 在导出图片右上角绘制：软件名+版本，以及每条可见线段的颜色色块与名称。
// 用 canvas 渲染成透明底 PNG，再由 Go 端叠加到拼接图上（不依赖系统字体，中英文都可）。
function buildExportLegend(plan) {
  const items = legendLineItems();
  if (!showMapLegend || !items.length) return null;

  const shown = items.slice(0, LEGEND_MAX_ITEMS);
  const more = items.length - shown.length;

  const base = 16;
  const padX = 14, padY = 12;
  const swW = 46, swH = 22, gapX = 12, rowGap = 8, titleGap = 10;
  const sans = '"Helvetica Neue", Helvetica, Arial, sans-serif';
  const titleFont = `700 ${Math.round(base * 1.15)}px ${sans}`;
  const labelFont = `500 ${base}px ${sans}`;

  // 先测量文本宽度（离屏 2d 上下文）
  const mctx = document.createElement('canvas').getContext('2d');
  const fmt = (name) => {
    mctx.font = labelFont;
    let t = name;
    if (mctx.measureText(t).width > 420) { // 超长名按宽度截断
      while (t.length > 1 && mctx.measureText(t + '…').width > 420) t = t.slice(0, -1);
      t += '…';
    }
    return t;
  };
  const labels = shown.map(it => fmt(it.name));
  let textW = 0;
  for (const t of labels) textW = Math.max(textW, mctx.measureText(t).width);
  mctx.font = titleFont;
  const title = `TrailMap ${appVersion || '?'}`;
  textW = Math.max(textW, mctx.measureText(title).width);

  const rows = shown.length + (more > 0 ? 1 : 0);
  const titleH = Math.round(base * 1.15) + 6;
  const legendW = padX * 2 + swW + gapX + textW;
  const legendH = padY * 2 + titleH + titleGap + rows * swH + Math.max(0, rows - 1) * rowGap;

  // 尺寸自适应：图例物理宽度约占导出图宽度的 20%（240~760px），大图自动放大以免显得过小。
  // dpr=2 只用于按 2 倍分辨率绘制保证锐利，物理尺寸按 target 反算，避免图例被放大一倍。
  const dpr = 2;
  const target = Math.min(760, Math.max(240, plan.w * 0.2));
  const scale = Math.max(0.45, Math.min(3.2, target / (legendW * dpr)));
  const canvas = document.createElement('canvas');
  canvas.width = Math.round(legendW * scale * dpr);
  canvas.height = Math.round(legendH * scale * dpr);
  const ctx = canvas.getContext('2d');
  ctx.scale(scale * dpr, scale * dpr);

  // 不加底色与边框：图例直接画在导出图上（背景完全透明）

  // 标题：软件名 + 版本
  ctx.fillStyle = '#111';
  ctx.font = titleFont;
  ctx.textBaseline = 'top';
  ctx.fillText(title, padX, padY);
  // 标题下分隔线
  const sepY = padY + titleH + Math.round(titleGap / 2) - 2;
  ctx.strokeStyle = 'rgba(0,0,0,0.18)';
  ctx.beginPath();
  ctx.moveTo(padX, sepY);
  ctx.lineTo(legendW - padX, sepY);
  ctx.stroke();

  // 图例行：色块（黑边框，GPXSee 风格）+ 名称
  let y = padY + titleH + titleGap;
  ctx.textBaseline = 'middle';
  for (let i = 0; i < shown.length; i++) {
    ctx.fillStyle = shown[i].color;
    ctx.fillRect(padX, y, swW, swH);
    ctx.strokeStyle = '#111';
    ctx.lineWidth = 1.5;
    ctx.strokeRect(padX, y, swW, swH);
    ctx.fillStyle = '#111';
    ctx.font = labelFont;
    ctx.fillText(labels[i], padX + swW + gapX, y + swH / 2);
    y += swH + rowGap;
  }
  if (more > 0) {
    ctx.fillStyle = '#555';
    ctx.font = labelFont;
    ctx.fillText(`… 另有 ${more} 条`, padX + swW + gapX, y + swH / 2);
  }
  return canvas.toDataURL('image/png');
}

function exportAttributionText(style) {
  const parts = [];
  for (const src of Object.values((style && style.sources) || {})) {
    const raw = src && src.attribution;
    if (!raw) continue;
    const doc = new DOMParser().parseFromString(String(raw), 'text/html');
    const value = (doc.body.textContent || '').replace(/\s+/g, ' ').trim();
    if (value && !parts.includes(value)) parts.push(value);
  }
  if (!parts.length) return '';
  let text = parts.join(' · ');
  if (/OpenStreetMap/i.test(text) && !/openstreetmap\.org\/copyright/i.test(text)) {
    text += ' · https://www.openstreetmap.org/copyright';
  }
  if (/OpenMapTiles/i.test(text) && !/openmaptiles\.org/i.test(text)) {
    text += ' · https://openmaptiles.org/';
  }
  if (/OpenFreeMap/i.test(text) && !/openfreemap\.org/i.test(text)) {
    text += ' · https://openfreemap.org/';
  }
  return text;
}

function buildExportAttribution(plan, style) {
  const value = exportAttributionText(style);
  if (!value) return null;
  const base = 16, padX = 12, padY = 9, lineH = 23, maxTextW = 1200;
  const font = `500 ${base}px "Helvetica Neue", Helvetica, Arial, sans-serif`;
  const measure = document.createElement('canvas').getContext('2d');
  measure.font = font;
  const lines = [];
  let line = '';
  for (const ch of Array.from(value)) {
    if (line && measure.measureText(line + ch).width > maxTextW) {
      lines.push(line);
      line = ch === ' ' ? '' : ch;
    } else {
      line += ch;
    }
  }
  if (line) lines.push(line);
  if (lines.length > 3) {
    lines.length = 3;
    let last = lines[2];
    while (last.length > 1 && measure.measureText(last + '…').width > maxTextW) last = last.slice(0, -1);
    lines[2] = last + '…';
  }
  let textW = 0;
  for (const s of lines) textW = Math.max(textW, measure.measureText(s).width);
  const baseW = Math.ceil(textW) + padX * 2;
  const baseH = lines.length * lineH + padY * 2;
  let scale = Math.max(0.8, Math.min(2.5, plan.w / 1800));
  scale = Math.min(scale, Math.max(0.2, (plan.w - 24) / baseW));
  const canvas = document.createElement('canvas');
  canvas.width = Math.max(1, Math.round(baseW * scale));
  canvas.height = Math.max(1, Math.round(baseH * scale));
  const ctx = canvas.getContext('2d');
  ctx.scale(scale, scale);
  ctx.fillStyle = 'rgba(255,255,255,0.84)';
  ctx.fillRect(0, 0, baseW, baseH);
  ctx.fillStyle = '#222';
  ctx.font = font;
  ctx.textBaseline = 'top';
  lines.forEach((s, i) => ctx.fillText(s, padX, padY + i * lineH));
  return canvas.toDataURL('image/png');
}

async function runExport(plan, suggestedName) {
  const App = window.go.main.App;
  const sessionID = await App.BeginExport(plan.w, plan.h);
  const container = document.createElement('div');
  container.id = 'export-map';
  document.body.appendChild(container);
  let exportMap = null;
  let finished = false;
  try {
    let style = FALLBACK_STYLE;
    if (!basemapBroken && currentMapId) {
      try { style = await fetchStyle(styleURL(currentMapId)); } catch (e) { /* 用兜底 */ }
    }
    exportMap = new maplibregl.Map({
      container,
      style,
      center: CENTER,
      zoom: plan.zoom,
      bearing: 0,
      pitch: 0,
      preserveDrawingBuffer: true,
      pixelRatio: 1, // 固定 1:1，保证 toDataURL 像素尺寸与分块网格一致
      interactive: false,
      attributionControl: false,
      fadeDuration: 0,
    });
    await onceEvent(exportMap, 'load');
    // 让离屏地图也参与「缩略图 / 类型图标」的异步回填
    window.__exportMap = exportMap;
    // 离屏地图的 style 已在 load 时就绪：直接放行，否则 refreshData 会挂在永不触发的 load 门禁上
    exportMap.__dataReady = true;
    ensureDataLayers(exportMap);
    if (pointIconStyleEnabled) {
      // 类型图标是异步解码的：先等位图齐了再刷数据，否则导出的点位全是彩色圆点
      try { await ensurePtypeIconsReady(); } catch (_) { /* 失败则退回圆点 */ }
      try { reregisterPtypeForMap(exportMap); } catch (_) { /* 同上 */ }
    }
    refreshData(exportMap);

    const progText = document.getElementById('export-progress-text');
    const progBar = document.getElementById('export-progress-bar');
    let done = 0;
    for (let row = 0; row < plan.rows; row++) {
      for (let col = 0; col < plan.cols; col++) {
          if (exportState && exportState.cancelled) throw new Error('cancelled');
          // 核心区域（目标图坐标）
          const cx0 = col * EXPORT_STEP, cy0 = row * EXPORT_STEP;
          const cw = Math.min(EXPORT_STEP, plan.w - cx0);
          const ch = Math.min(EXPORT_STEP, plan.h - cy0);
          // 渲染区域 = 核心四向外扩 128px（不裁剪，超界部分由 Go 端丢弃）
          const centerPx = [plan.px0 + cx0 - EXPORT_OVERLAP + EXPORT_VIEW / 2,
            plan.py0 + cy0 - EXPORT_OVERLAP + EXPORT_VIEW / 2];
          const [lng, lat] = worldToLngLat(centerPx[0], centerPx[1], plan.ws);
          exportMap.jumpTo({ center: [lng, lat], zoom: plan.zoom, bearing: 0, pitch: 0 });
          await waitIdle(exportMap, 30000);
          const raw = exportMap.getCanvas().toDataURL('image/png');
          const cropped = await cropChunk(raw, cw, ch);
          await App.ExportChunk(sessionID, cx0, cy0, cropped);
          done++;
          progText.textContent = `正在导出：第 ${done}/${plan.total} 块`;
          progBar.value = done / plan.total;
        }
      }
      // 右上角图例（软件名+版本 & 线段颜色），叠加在拼好的图上
      const legend = buildExportLegend(plan);
      if (legend) {
        try {
          await App.ExportLegend(sessionID, legend);
        } catch (e) {
          console.warn('导出图例绘制失败:', e);
        }
      }
      const attribution = buildExportAttribution(plan, style);
      if (attribution) await App.ExportAttribution(sessionID, attribution);
      const path = await App.FinishExport(sessionID, suggestedName);
      finished = true;
      if (path) {
        setStatus('已导出: ' + path, 'ok');
      } else {
        setStatus('导出已取消（未保存）', 'warn');
      }
    } finally {
      if (!finished) App.CancelExport(sessionID).catch(() => {});
      if (exportMap) exportMap.remove();
      window.__exportMap = null;
      container.remove();
    }
}

// ---------- 导出面板与进度模态 ----------
const exportPanel = document.getElementById('export-panel');
const exportModal = document.getElementById('export-modal');
const exportZoomInput = document.getElementById('export-zoom');

function readExportParams() {
  const zoom = parseInt(exportZoomInput.value, 10);
  const padX = clampNum(document.getElementById('export-pad-x').value, 0, 50, 3);
  const padY = clampNum(document.getElementById('export-pad-y').value, 0, 50, 3);
  return { zoom: isNaN(zoom) ? 13 : zoom, padX, padY };
}

function updateExportEstimate() {
  const { zoom, padX, padY } = readExportParams();
  const estEl = document.getElementById('export-estimate');
  const warnEl = document.getElementById('export-warn');
  const confirmBtn = document.getElementById('export-confirm');
  const plan = computeExportPlan(zoom, padX, padY);
  const err = planError(plan);
  if (!plan) {
    estEl.textContent = '—';
  } else {
    estEl.textContent = `预计尺寸 ${plan.w} × ${plan.h} px · 分块 ${plan.cols}×${plan.rows} = ${plan.total} 块`;
  }
  if (err) {
    warnEl.textContent = err;
    warnEl.hidden = false;
    confirmBtn.disabled = true;
  } else {
    warnEl.hidden = true;
    confirmBtn.disabled = false;
  }
  return err === null ? plan : null;
}

document.getElementById('btn-export').addEventListener('click', () => {
  // 导出面板打开时应用配置默认值（若用户未在本次会话手动改过）
  if (appDefaults && !exportTouched) {
    if (appDefaults.exportZoom) exportZoomInput.value = appDefaults.exportZoom;
    if (appDefaults.exportPadKm !== undefined) {
      document.getElementById('export-pad-x').value = appDefaults.exportPadKm;
      document.getElementById('export-pad-y').value = appDefaults.exportPadKm;
    }
  }
  exportPanel.hidden = false;
  updateExportEstimate();
});
let exportTouched = false;
exportZoomInput.addEventListener('input', () => { exportTouched = true; });
document.getElementById('export-pad-x').addEventListener('input', () => { exportTouched = true; });
document.getElementById('export-pad-y').addEventListener('input', () => { exportTouched = true; });
exportZoomInput.addEventListener('input', updateExportEstimate);
document.getElementById('export-pad-x').addEventListener('input', updateExportEstimate);
document.getElementById('export-pad-y').addEventListener('input', updateExportEstimate);
document.getElementById('export-close').addEventListener('click', () => {
  exportPanel.hidden = true;
});
document.getElementById('export-confirm').addEventListener('click', async () => {
  const plan = updateExportEstimate();
  if (!plan) return;
  if (!window.go || !window.go.main || !window.go.main.App) {
    setStatus('浏览器调试模式不支持导出（无 Go 绑定），请使用桌面应用', 'warn');
    return;
  }
  exportPanel.hidden = true;
  exportModal.hidden = false;
  document.getElementById('export-progress-text').textContent = '正在导出：第 0/' + plan.total + ' 块';
  document.getElementById('export-progress-bar').value = 0;
  exportState = { cancelled: false };
  try {
    await runExport(plan, `轨迹图-z${plan.zoom}.png`);
  } catch (e) {
    if (String(e.message).includes('cancelled')) {
      setStatus('导出已取消', 'warn');
    } else {
      setStatus('导出失败: ' + (e.message || e), 'warn');
    }
  } finally {
    exportState = null;
    exportModal.hidden = true;
  }
});
document.getElementById('export-abort').addEventListener('click', () => {
  if (exportState) exportState.cancelled = true;
});

// ==================== 条目样式设置弹窗 ====================
const styleModal = document.getElementById('style-modal');
let styleEditing = null; // {entryId, snapshot}

const STYLE_FIELD_INPUTS = [
  ['color', 'style-color'],
  ['lineStyle', 'style-line-style'],
  ['mileageInterval', 'style-mileage-interval'],
  ['labelColor', 'style-label-color'],
  ['markerColor', 'style-marker-color'],
  ['lineWidth', 'style-line-width'],
  ['lineOpacity', 'style-line-opacity'],
  ['labelSize', 'style-label-size'],
  ['markerSize', 'style-marker-size'],
];

// 下拉框赋值：命中已有选项就选中；否则补一个临时选项，避免显示为空而丢配置
function setSelectValue(sel, value) {
  const v = String(value);
  if (!Array.from(sel.options).some(o => o.value === v)) {
    const opt = document.createElement('option');
    opt.value = v;
    opt.textContent = v + ' 公里';
    sel.appendChild(opt);
  }
  sel.value = v;
}

function clampNum(v, lo, hi, def) {
  const n = parseFloat(v);
  if (isNaN(n)) return def;
  return Math.min(hi, Math.max(lo, n));
}

function updateStyleRangeLabels() {
  document.getElementById('style-line-width-val').textContent =
    document.getElementById('style-line-width').value;
  document.getElementById('style-line-opacity-val').textContent =
    document.getElementById('style-line-opacity').value;
}

// v1.6.0 样式分离：线段子项只保留线段相关字段（轨迹颜色/粗细/透明度、里程颜色/大小）；
// 标记点位子项只保留点位颜色（圆点或图标+字体）、图标使用默认色与点位字体大小。
const STYLE_ROW_VISIBILITY = {
  // inputId: 'line' 仅线段条目 / 'marker' 仅标记点位条目
  'style-name': 'line',
  'style-color': 'line',
  'style-line-style': 'line',
  'style-mileage-interval': 'line',
  'style-label-color': 'marker',
  'style-icon-default-color': 'marker',
  'style-marker-color': 'line',
  'style-line-width': 'line',
  'style-line-opacity': 'line',
  'style-label-size': 'marker',
  'style-marker-size': 'line',
};

function openStyleModal(entryId) {
  const e = entries.find(x => x.id === entryId);
  if (!e) return;
  styleEditing = { entryId, snapshot: Object.assign({}, e.style) };
  const kind = e.isMarker ? 'marker' : 'line';
  for (const [inputId, scope] of Object.entries(STYLE_ROW_VISIBILITY)) {
    const label = document.querySelector(`label[for="${inputId}"]`);
    const row = label && label.closest('.panel-row');
    if (row) row.style.display = (scope === 'both' || scope === kind) ? '' : 'none';
  }
  document.getElementById('style-modal-title').textContent =
    (e.isMarker ? '点位样式设置：' : '名称及样式设置：') + childDisplayName(e);
  for (const [key, inputId] of STYLE_FIELD_INPUTS) {
    document.getElementById(inputId).value = e.style[key];
  }
  // 旧会话缓存的样式可能缺少 lineStyle（下拉框收到空值会显示空白）
  if (!e.style.lineStyle) document.getElementById('style-line-style').value = 'solid';
  if (e.style.mileageInterval === undefined || e.style.mileageInterval === null) {
    document.getElementById('style-mileage-interval').value = '0';
  }
  document.getElementById('style-icon-default-color').checked = !!e.style.iconDefaultColor;
  document.getElementById('style-name').value = e.isMarker ? '' : childDisplayName(e);
  updateStyleRangeLabels();
  styleModal.hidden = false;
}

// 实时预览：读取弹窗输入写入 entry.style 并刷新地图/侧栏
function applyStyleInputs() {
  if (!styleEditing) return;
  const e = entries.find(x => x.id === styleEditing.entryId);
  if (!e) return;
  e.style.color = document.getElementById('style-color').value;
  const ls = document.getElementById('style-line-style').value;
  e.style.lineStyle = ['solid', 'dashed', 'points', 'arrows', 'dasharrows'].includes(ls) ? ls : 'solid';
  e.style.mileageInterval = parseFloat(document.getElementById('style-mileage-interval').value) || 0;
  e.style.labelColor = document.getElementById('style-label-color').value;
  e.style.markerColor = document.getElementById('style-marker-color').value;
  e.style.lineWidth = clampNum(document.getElementById('style-line-width').value, 1, 10, 3);
  e.style.lineOpacity = clampNum(document.getElementById('style-line-opacity').value, 0.1, 1, 1);
  e.style.labelSize = clampNum(document.getElementById('style-label-size').value, 8, 24, 12);
  e.style.markerSize = clampNum(document.getElementById('style-marker-size').value, 8, 24, 10);
  e.style.iconDefaultColor = document.getElementById('style-icon-default-color').checked;
  updateStyleRangeLabels();
  refreshData(map);
  renderSidebar();
}

for (const [, inputId] of STYLE_FIELD_INPUTS) {
  document.getElementById(inputId).addEventListener('input', applyStyleInputs);
}
document.getElementById('style-icon-default-color').addEventListener('change', applyStyleInputs);

document.getElementById('style-ok').addEventListener('click', () => {
  applyStyleInputs();
  // 组已 pin 时同步子线样式配置；名称改动同样在这里落地（弹窗输入不做事时改名，
  // 避免每敲一个字就重排侧栏和地图）
  if (styleEditing) {
    const e = entries.find(x => x.id === styleEditing.entryId);
    if (e) {
      const newName = document.getElementById('style-name').value.trim();
      if (!e.isMarker && newName && newName !== childDisplayName(e)) renameEntry(e, newName);
      syncSessionGroup(groups.find(x => x.id === e.groupId));
    }
  }
  styleEditing = null;
  styleModal.hidden = true;
});
document.getElementById('style-cancel-btn').addEventListener('click', () => {
  if (styleEditing) {
    const e = entries.find(x => x.id === styleEditing.entryId);
    if (e) {
      e.style = styleEditing.snapshot;
      refreshData(map);
      renderSidebar();
    }
  }
  styleEditing = null;
  styleModal.hidden = true;
});
document.getElementById('style-default').addEventListener('click', () => {
  if (!styleEditing) return;
  const e = entries.find(x => x.id === styleEditing.entryId);
  if (!e) return;
  const def = defaultStyle(e.color); // 颜色回到调色板分配色
  e.style = def;
  for (const [key, inputId] of STYLE_FIELD_INPUTS) {
    document.getElementById(inputId).value = def[key];
  }
  document.getElementById('style-icon-default-color').checked = def.iconDefaultColor;
  updateStyleRangeLabels();
  refreshData(map);
  renderSidebar();
});

// ==================== 重采样 DEM 剖面（分析管线统一数据源） ====================
// entry.profile = {distances[], eles[], cumAscent[], cumDescent[], allInvalid}
async function ensureProfile(e) {
  if (!shouldUseProfile()) return;
  if (e.profile || e.profileLoading || e.profileFailed) return;
  const lines = entryLines(e);
  if (!lines.length) { e.profileFailed = true; return; }
  if (!window.go || !window.go.main || !window.go.main.App) { e.profileFailed = true; return; }
  e.profileLoading = true;
  try {
    const raw = await window.go.main.App.ElevProfile(JSON.stringify({ lines, useDem: useDemEle, filtered: true }));
    const p = JSON.parse(raw);
    if (p.allInvalid) {
      e.profileFailed = true; // 回退旧逻辑
      setStatus(`「${e.name}」DEM 高程不可用，爬升统计使用原始高程`, 'warn');
    } else {
      // 浮点精简
      p.distances = p.distances.map(v => Math.round(v * 1000) / 1000);
      e.profile = p;
    }
  } catch (err) {
    e.profileFailed = true;
    console.warn('ElevProfile 失败:', err);
  }
  e.profileLoading = false;
  refreshProfile();
  renderInfoPanels();
  renderSidebar();
}

// 剖面上距离 d（km）处的海拔/累计爬升/累计下降（线性插值）
function profileAt(p, d) {
  if (!p || !p.distances || !p.distances.length) return null;
  const ds = p.distances;
  if (d <= ds[0]) return { ele: p.eles[0], asc: p.cumAscent[0], desc: p.cumDescent[0] };
  const last = ds.length - 1;
  if (d >= ds[last]) return { ele: p.eles[last], asc: p.cumAscent[last], desc: p.cumDescent[last] };
  let lo = 0, hi = last;
  while (hi - lo > 1) {
    const mid = (lo + hi) >> 1;
    if (ds[mid] <= d) lo = mid; else hi = mid;
  }
  const t = (d - ds[lo]) / (ds[hi] - ds[lo] || 1);
  return {
    ele: p.eles[lo] + (p.eles[hi] - p.eles[lo]) * t,
    asc: p.cumAscent[lo] + (p.cumAscent[hi] - p.cumAscent[lo]) * t,
    desc: p.cumDescent[lo] + (p.cumDescent[hi] - p.cumDescent[lo]) * t,
  };
}

// ==================== 测距工具 ====================
let measureMode = false;
let measureCoords = [];

function fmtDist(km) {
  return km < 1 ? `${Math.round(km * 1000)} m` : `${km.toFixed(1)} km`;
}

function buildMeasureFC() {
  const fc = { type: 'FeatureCollection', features: [] };
  let acc = 0;
  measureCoords.forEach((c, i) => {
    if (i > 0) acc += haversineKm(measureCoords[i - 1], c);
    fc.features.push({
      type: 'Feature',
      geometry: { type: 'Point', coordinates: c },
      properties: { label: i === 0 ? '' : fmtDist(acc) },
    });
  });
  if (measureCoords.length >= 2) {
    fc.features.push({
      type: 'Feature',
      geometry: { type: 'LineString', coordinates: measureCoords },
      properties: {},
    });
  }
  return fc;
}

// 测距图层独立于轨迹图层（仅主地图；不进导出地图）
function ensureMeasureLayers() {
  if (!map.getSource('measure')) {
    map.addSource('measure', { type: 'geojson', data: buildMeasureFC() });
  }
  if (!map.getLayer('measure-line')) {
    map.addLayer({
      id: 'measure-line', type: 'line', source: 'measure',
      filter: ['==', ['geometry-type'], 'LineString'],
      layout: { 'line-cap': 'round', 'line-join': 'round' },
      paint: { 'line-color': '#ffd54f', 'line-width': 3, 'line-dasharray': [2, 1.2] },
    });
  }
  if (!map.getLayer('measure-point')) {
    map.addLayer({
      id: 'measure-point', type: 'circle', source: 'measure',
      filter: ['==', ['geometry-type'], 'Point'],
      paint: {
        'circle-radius': 5, 'circle-color': '#ffd54f',
        'circle-stroke-color': '#333', 'circle-stroke-width': 1.5,
      },
    });
  }
  if (!map.getLayer('measure-label')) {
    map.addLayer({
      id: 'measure-label', type: 'symbol', source: 'measure',
      filter: ['all', ['==', ['geometry-type'], 'Point'], ['!=', ['get', 'label'], '']],
      layout: {
        'text-field': ['get', 'label'],
        'text-size': 12,
        'text-variable-anchor': ['top', 'bottom', 'right', 'left'],
        'text-radial-offset': 0.9,
        'text-justify': 'auto',
      },
      paint: {
        'text-color': '#ffe082',
        'text-halo-color': '#1b2636', 'text-halo-width': 1.6,
      },
    });
  }
}

function refreshMeasure() {
  ensureMeasureLayers();
  const s = map.getSource('measure');
  if (s) s.setData(buildMeasureFC());
}

class MeasureControl {
  onAdd(m) {
    this._container = document.createElement('div');
    this._container.className = 'maplibregl-ctrl measure-control';
    this._btn = document.createElement('button');
    this._btn.type = 'button';
    this._btn.title = '测距：点击地图取点，双击/再点本按钮结束，ESC 取消';
    this._btn.textContent = '测';
    this._btn.addEventListener('click', toggleMeasure);
    this._container.appendChild(this._btn);
    return this._container;
  }
  onRemove() { this._container.remove(); }
}
const measureControl = new MeasureControl();
map.addControl(measureControl, 'top-left');

function startMeasure() {
  measureMode = true;
  measureCoords = []; // 开始新一次测距，清空上次结果
  measureControl._btn.classList.add('active');
  map.getCanvas().style.cursor = 'crosshair';
  map.doubleClickZoom.disable();
  refreshMeasure();
  setStatus('测距中：点击地图添加测点，双击结束，ESC 取消', 'ok');
}

function endMeasure() {
  measureMode = false;
  measureControl._btn.classList.remove('active');
  map.getCanvas().style.cursor = '';
  map.doubleClickZoom.enable();
  if (measureCoords.length >= 2) {
    setStatus('测距结果：' + fmtDist(lineLengthKm(measureCoords)), 'ok');
  } else {
    measureCoords = [];
    refreshMeasure();
    refreshStatus();
  }
}

function cancelMeasure() {
  measureMode = false;
  measureCoords = [];
  measureControl._btn.classList.remove('active');
  map.getCanvas().style.cursor = '';
  map.doubleClickZoom.enable();
  refreshMeasure();
  refreshStatus();
}

function toggleMeasure() {
  if (measureMode) endMeasure(); else startMeasure();
}

map.on('click', (e) => {
  if (!measureMode) return;
  measureCoords.push([e.lngLat.lng, e.lngLat.lat]);
  refreshMeasure();
});
map.on('dblclick', (e) => {
  if (!measureMode) return;
  e.preventDefault();
  // 双击会先产生两个 click（同位置两个重复点），去掉多余的
  while (measureCoords.length >= 2 &&
    haversineKm(measureCoords[measureCoords.length - 1], measureCoords[measureCoords.length - 2]) < 1e-6) {
    measureCoords.pop();
  }
  endMeasure();
  refreshMeasure();
});
document.addEventListener('keydown', (e) => {
  if (e.key === 'Escape' && (measureMode || measureCoords.length > 0)) cancelMeasure();
  if (e.key === 'Escape' && mapPickMode) setMapPickMode(false);
});

// ==================== 轨迹爬升图 ====================
const profileBar = document.getElementById('profile-bar');
const profileCanvas = document.getElementById('profile-canvas');

// 收集可见且含高程的轨迹剖面：{distKm[], ele[], color}
function collectProfiles() {
  const out = [];
  for (const e of entries) {
    if (!e.visible) continue;
    for (const f of e.fc.features) {
      const g = f.geometry || {};
      const lines = g.type === 'LineString' ? [g.coordinates]
        : g.type === 'MultiLineString' ? g.coordinates : [];
      // 开「本地高程」且有 DEM 剖面则用之（更平滑）；关态用原始曲线
      if (shouldUseProfile() && e.profile && e.profile.distances && e.profile.distances.length > 1) {
        // DEM 剖面跨全部线段累计里程，点位竖线用 entry 全部线投影
        out.push({ distKm: e.profile.distances, ele: e.profile.eles, color: e.style.color, entry: e, fromProfile: true });
        continue;
      }
      for (const coords of lines) {
        const pts = coords.filter(c => getEle(e, c) !== null);
        if (pts.length < 2) continue;
        const dist = [0], ele = [getEle(e, pts[0])];
        for (let i = 1; i < pts.length; i++) {
          dist.push(dist[i - 1] + haversineKm(pts[i - 1], pts[i]));
          ele.push(getEle(e, pts[i]));
        }
        // 原始曲线每条线一条剖面，点位竖线只投影到本条线
        out.push({ distKm: dist, ele, color: e.style.color, entry: e, line: coords });
      }
    }
  }
  return out;
}

function niceStep(range, targetTicks) {
  const raw = range / targetTicks;
  const mag = Math.pow(10, Math.floor(Math.log10(raw)));
  for (const m of [1, 2, 5, 10]) {
    if (m * mag >= raw) return m * mag;
  }
  return 10 * mag;
}

function drawProfile() {
  const dpr = window.devicePixelRatio || 1;
  const w = profileBar.clientWidth, h = profileBar.clientHeight;
  if (w === 0) return;
  profileCanvas.width = w * dpr;
  profileCanvas.height = h * dpr;
  const ctx = profileCanvas.getContext('2d');
  ctx.scale(dpr, dpr);
  ctx.clearRect(0, 0, w, h);

  const series = collectProfiles();
  if (series.length === 0) {
    ctx.fillStyle = '#ccc';
    ctx.font = '13px sans-serif';
    ctx.textAlign = 'center';
    ctx.fillText('可见轨迹无高程数据', w / 2, h / 2);
    return;
  }
  const maxKm = Math.max(...series.map(s => s.distKm[s.distKm.length - 1]));
  let minEle = Infinity, maxEle = -Infinity;
  for (const s of series) for (const v of s.ele) { minEle = Math.min(minEle, v); maxEle = Math.max(maxEle, v); }
  if (maxEle - minEle < 10) { maxEle += 5; minEle -= 5; }
  const elePad = (maxEle - minEle) * 0.08;
  minEle -= elePad; maxEle += elePad;

  // 先收集在轨迹上的点位标注（偏距 ≤200m，与详情面板同口径）
  const markers = [];
  for (const s of series) {
    if (!s.entry) continue;
    const lines = s.fromProfile ? entryLines(s.entry) : [s.line];
    for (const f of s.entry.fc.features) {
      if ((f.geometry || {}).type !== 'Point') continue;
      const proj = projectPointToTrack(s.entry, f.geometry.coordinates, lines);
      if (!proj || proj.offM > 200) continue;
      const ele = seriesEleAt(s, proj.alongKm);
      if (ele === null) continue;
      markers.push({ km: proj.alongKm, ele,
        name: (f.properties && f.properties.name) || '（未命名）', color: s.color });
    }
  }

  // 横轴共享：所有剖面共用 0–maxKm（各自按自身里程绘制，共享刻度上限）
  const padL = 48, padR = 14, padT = 12, padB = markers.length ? 58 : 24;
  const plotW = w - padL - padR, plotH = h - padT - padB;
  const x = km => padL + (km / maxKm) * plotW;
  const y = ele => padT + (1 - (ele - minEle) / (maxEle - minEle)) * plotH;

  // 坐标轴与刻度
  ctx.strokeStyle = '#999';
  ctx.fillStyle = '#ddd';
  ctx.lineWidth = 1;
  ctx.font = '10px sans-serif';
  ctx.textAlign = 'center';
  ctx.beginPath();
  ctx.moveTo(padL, padT); ctx.lineTo(padL, padT + plotH); ctx.lineTo(padL + plotW, padT + plotH);
  ctx.stroke();
  const xStep = niceStep(maxKm, 6);
  for (let v = 0; v <= maxKm + 1e-9; v += xStep) {
    const px = x(v);
    ctx.beginPath(); ctx.moveTo(px, padT + plotH); ctx.lineTo(px, padT + plotH + 4); ctx.stroke();
    ctx.fillText((Math.round(v * 10) / 10) + '', px, padT + plotH + 15);
  }
  ctx.textAlign = 'right';
  const yStep = niceStep(maxEle - minEle, 4);
  for (let v = Math.ceil(minEle / yStep) * yStep; v <= maxEle; v += yStep) {
    const py = y(v);
    ctx.beginPath(); ctx.moveTo(padL - 4, py); ctx.lineTo(padL, py); ctx.stroke();
    ctx.fillText(Math.round(v) + '', padL - 6, py + 3);
  }
  ctx.textAlign = 'left';
  ctx.fillText('km', padL + plotW - 16, padT + plotH + 15);
  ctx.fillText('m', 6, padT + 8);

  // 剖面曲线
  for (const s of series) {
    ctx.strokeStyle = s.color;
    ctx.lineWidth = 1.5;
    ctx.beginPath();
    s.distKm.forEach((d, i) => {
      const px = x(d), py = y(s.ele[i]);
      if (i === 0) ctx.moveTo(px, py); else ctx.lineTo(px, py);
    });
    ctx.stroke();
  }

  // 点位标注：海拔在圆点旁；名称在横轴下方 45° 旋转，重叠抽稀
  ctx.font = '10px sans-serif';
  const labelXs = [];
  for (const mk of markers) {
    const px = x(mk.km), py = y(mk.ele);
    ctx.strokeStyle = mk.color;
    ctx.lineWidth = 1;
    ctx.setLineDash([3, 3]);
    ctx.beginPath(); ctx.moveTo(px, padT + plotH); ctx.lineTo(px, py); ctx.stroke();
    ctx.setLineDash([]);
    ctx.fillStyle = mk.color;
    ctx.beginPath(); ctx.arc(px, py, 3, 0, Math.PI * 2); ctx.fill();
    ctx.strokeStyle = '#fff';
    ctx.beginPath(); ctx.arc(px, py, 3, 0, Math.PI * 2); ctx.stroke();
    // 海拔：圆点旁
    const nearRight = px > padL + plotW - 50;
    ctx.textAlign = nearRight ? 'right' : 'left';
    const tx = nearRight ? px - 5 : px + 5;
    const eleY = Math.max(padT + 12, py - 6);
    ctx.lineWidth = 3;
    ctx.strokeStyle = 'rgba(0,0,0,0.75)';
    ctx.strokeText(Math.round(mk.ele) + ' m', tx, eleY);
    ctx.fillStyle = '#fff';
    ctx.fillText(Math.round(mk.ele) + ' m', tx, eleY);
    // 点位名：横轴下方 45° 旋转，重叠抽稀
    const approxW = mk.name.length * 10 * 0.5 + 12;
    if (labelXs.every(v => Math.abs(v - px) > approxW)) {
      labelXs.push(px);
      ctx.save();
      ctx.translate(px, padT + plotH + 18);
      ctx.rotate(-Math.PI / 4);
      ctx.textAlign = 'right';
      ctx.fillStyle = mk.color;
      ctx.fillText(mk.name, 0, 0);
      ctx.restore();
    }
  }
}

// 剖面序列上距离 d（km）处的海拔（线性插值；无数据返回 null）
function seriesEleAt(s, d) {
  const ds = s.distKm;
  if (!ds || !ds.length) return null;
  if (d <= ds[0]) return s.ele[0];
  const last = ds.length - 1;
  if (d >= ds[last]) return s.ele[last];
  let lo = 0, hi = last;
  while (hi - lo > 1) {
    const mid = (lo + hi) >> 1;
    if (ds[mid] <= d) lo = mid; else hi = mid;
  }
  const t = (d - ds[lo]) / (ds[hi] - ds[lo] || 1);
  return s.ele[lo] + (s.ele[hi] - s.ele[lo]) * t;
}

function refreshProfile() {
  if (!document.getElementById('show-profile').checked) {
    profileBar.hidden = true;
    return;
  }
  profileBar.hidden = false;
  drawProfile();
}

document.getElementById('show-profile').addEventListener('change', refreshProfile);
// 右上角 ×：关闭并同步取消「爬升图」勾选
document.getElementById('profile-close').addEventListener('click', () => {
  document.getElementById('show-profile').checked = false;
  refreshProfile();
});
// 条目增删/显隐/样式修改都会经过 renderSidebar，统一在此联动重绘
const _renderSidebarOrig = renderSidebar;
renderSidebar = function () {
  _renderSidebarOrig();
  refreshProfile();
};
new ResizeObserver(() => { if (!profileBar.hidden) drawProfile(); }).observe(document.getElementById('map'));

// ==================== 条目选中与信息面板 ====================
let selectedIds = []; // 按点击先后顺序

// 单选：点击另一条目替换当前选中；再点当前选中取消
function toggleSelect(id) {
  if (selectedIds.length === 1 && selectedIds[0] === id) {
    selectedIds = [];
  } else {
    selectedIds = [id];
    const e = entries.find(x => x.id === id);
    if (e) fitToEntry(e);
  }
  renderSidebar();
  renderInfoPanels();
  refreshSelLayers(map); // 选中高亮图层同步
}

// 条目经纬度外接框
function entryBBox(e) {
  let minLng = Infinity, minLat = Infinity, maxLng = -Infinity, maxLat = -Infinity;
  for (const f of e.fc.features) {
    const g = f.geometry || {};
    const walk = (coords, depth) => {
      if (depth === 0) {
        minLng = Math.min(minLng, coords[0]); maxLng = Math.max(maxLng, coords[0]);
        minLat = Math.min(minLat, coords[1]); maxLat = Math.max(maxLat, coords[1]);
      } else for (const c of coords) walk(c, depth - 1);
    };
    if (g.type === 'Point') walk(g.coordinates, 0);
    else if (g.type === 'MultiPoint' || g.type === 'LineString') walk(g.coordinates, 1);
    else if (g.type === 'MultiLineString' || g.type === 'Polygon') walk(g.coordinates, 2);
    else if (g.type === 'MultiPolygon') walk(g.coordinates, 3);
  }
  if (!isFinite(minLng)) return null;
  return [[minLng, minLat], [maxLng, maxLat]];
}

function fitToEntry(e) {
  const bbox = entryBBox(e);
  if (!bbox) return;
  map.fitBounds(bbox, { padding: 80, maxZoom: 15, duration: 600 });
}

// 条目的全部 LineString 坐标组
function entryLines(e) {
  const lines = [];
  for (const f of e.fc.features) {
    const g = f.geometry || {};
    if (g.type === 'LineString') lines.push(g.coordinates);
    else if (g.type === 'MultiLineString') lines.push(...g.coordinates);
  }
  return lines;
}

// 线段指标：总里程/爬升/下降（高程逐段累加；无高程返回 null）
function entryMetrics(e) {
  const lines = entryLines(e);
  if (!lines.length) return null;
  // 口径：仅「本地高程」开且有 DEM 剖面时用其累计末值；关态=原始数据简单累加
  if (shouldUseProfile() && e.profile && e.profile.cumAscent && e.profile.cumAscent.length) {
    const n = e.profile.cumAscent.length - 1;
    let km = 0;
    for (const c of lines) km += lineLengthKm(c);
    return { km, ascent: e.profile.cumAscent[n], descent: e.profile.cumDescent[n] };
  }
  let km = 0, asc = 0, desc = 0, hasEle = false;
  for (const coords of lines) {
    km += lineLengthKm(coords);
    for (let i = 1; i < coords.length; i++) {
      const ea = getEle(e, coords[i - 1]), eb = getEle(e, coords[i]);
      if (ea !== null && eb !== null) {
        hasEle = true;
        const d = eb - ea;
        if (d > 0) asc += d; else desc -= d;
      }
    }
  }
  return { km, ascent: hasEle ? asc : null, descent: hasEle ? desc : null };
}

// 点位投影到最近轨迹线段：{alongKm, offM, ele|null}；无轨迹线返回 null
function projectPointToTrack(entry, pt, lines) {
  if (!lines.length) return null;
  const kx = 111.32 * Math.cos(pt[1] * Math.PI / 180); // km/°经度
  const ky = 111.32;                                   // km/°纬度
  const px = pt[0] * kx, py = pt[1] * ky;
  let best = null;
  for (const coords of lines) {
    let acc = 0;
    for (let i = 1; i < coords.length; i++) {
      const a = coords[i - 1], b = coords[i];
      const ax = a[0] * kx, ay = a[1] * ky;
      const dx = (b[0] - a[0]) * kx, dy = (b[1] - a[1]) * ky;
      const len2 = dx * dx + dy * dy;
      const t = len2 > 0 ? Math.min(1, Math.max(0, ((px - ax) * dx + (py - ay) * dy) / len2)) : 0;
      const offKm = Math.hypot(px - (ax + t * dx), py - (ay + t * dy));
      const segKm = haversineKm(a, b);
      if (!best || offKm < best.offKm) {
        const ea = getEle(entry, a), eb = getEle(entry, b);
        const ele = (ea !== null && eb !== null) ? ea + t * (eb - ea) : null;
        best = { alongKm: acc + t * segKm, offKm, offM: offKm * 1000, ele };
      }
      acc += segKm;
    }
  }
  return best;
}

// 分析按钮可用态：有轨迹线 + 至少一个勾选点位（轨迹分析/用时分析共用）
function analysisBtnState(panel, e, lines, points) {
  const btns = panel.querySelectorAll('.info-actions .btn-needs-track');
  if (!btns.length) return;
  const checkedCount = points.filter((f, i) => e.analysisSel && e.analysisSel.has(i) &&
    pointVisibleForLineEntry(f, e)).length;
  const can = lines.length > 0 && checkedCount > 0;
  for (const btn of btns) {
    btn.disabled = !can;
    btn.title = can ? '' : (lines.length === 0 ? '该条目没有轨迹线段，无法分析' : '请先勾选至少一个点位');
  }
}

// 逐点显隐合并刷新（约100ms）：连续勾选只触发一次地图重绘与摘要更新
let pointVisTimer = null;
function schedulePointVisRefresh() {
  if (pointVisTimer) clearTimeout(pointVisTimer);
  pointVisTimer = setTimeout(() => {
    pointVisTimer = null;
    refreshData(map);  // 地图点位显隐（visFilter hidden 条件）
    renderSidebar();   // 子线摘要「显示数」
    refreshStatus();
  }, 100);
}

// 标记点位详情面板：点位计数 + 复选框/点位/经度/纬度表格（逐点控制地图显示，
// hidden 状态只存 entry fc properties，重开面板保持，不影响导出）+ 编辑点位/导出点位
function buildMarkerPanelBody(panel, e, id) {
  const metrics = document.createElement('div');
  metrics.className = 'info-metrics';
  const renderMetrics = () => {
    const ps = markerPointStats(e);
    metrics.innerHTML = `点位 <b>${ps.total}</b> · 显示 <b>${ps.shown}</b>`;
  };
  renderMetrics();
  panel.appendChild(metrics);

  const pointFeats = e.fc.features.filter(f =>
    ['Point', 'MultiPoint'].includes((f.geometry || {}).type));
  if (pointFeats.length > 0) {
    const wrap = document.createElement('div');
    wrap.className = 'info-table-wrap';
    const table = document.createElement('table');
    const thead = document.createElement('thead');
    const headTr = document.createElement('tr');
    const thCb = document.createElement('th');
    const selAll = document.createElement('input');
    selAll.type = 'checkbox';
    selAll.title = '全选 / 取消全选（地图显示）';
    thCb.appendChild(selAll);
    headTr.appendChild(thCb);
    // 三列可点击排序（复选框列不排序）；默认 key=null 保持加载顺序；
    // 排序只影响面板显示，不改 fc 顺序与导出；状态记在条目上重开保持
    if (!e.markerSort) e.markerSort = { key: null, dir: 1 };
    for (const [key, label] of [['name', '点位'], ['lng', '经度'], ['lat', '纬度']]) {
      const th = document.createElement('th');
      th.textContent = label;
      th.className = 'sortable';
      th.title = '点击切换排序';
      if (e.markerSort.key === key) {
        const ind = document.createElement('span');
        ind.className = 'sort-ind';
        ind.textContent = e.markerSort.dir === 1 ? '▲' : '▼';
        th.appendChild(ind);
      }
      th.addEventListener('click', () => {
        if (e.markerSort.key === key) e.markerSort.dir = -e.markerSort.dir;
        else e.markerSort = { key, dir: 1 };
        renderInfoPanels();
      });
      headTr.appendChild(th);
    }
    thead.appendChild(headTr);
    table.appendChild(thead);
    const tbody = document.createElement('tbody');
    const isShown = f => !(f.properties && f.properties.hidden);
    const setShown = (f, shown) => {
      f.properties = f.properties || {};
      if (shown) delete f.properties.hidden;
      else f.properties.hidden = true;
    };
    const updateSelAll = () => {
      const cbs = Array.from(tbody.querySelectorAll('input[type=checkbox]'));
      const checked = cbs.filter(c => c.checked);
      selAll.checked = cbs.length > 0 && checked.length === cbs.length;
      selAll.indeterminate = checked.length > 0 && checked.length < cbs.length;
    };
    // 行数据（复选框闭包直接绑定 feature 引用，排序后显隐联动不丢）
    const rowsData = pointFeats.map((f, pi) => {
      const g = f.geometry || {};
      const c = g.type === 'Point' ? g.coordinates : (g.coordinates || [])[0];
      return {
        f, pi, c,
        name: (f.properties && f.properties.name) || '（未命名）',
        lng: c ? c[0] : null,
        lat: c ? c[1] : null,
      };
    });
    if (e.markerSort.key) {
      const { key, dir } = e.markerSort;
      rowsData.sort((a, b) => {
        const va = a[key], vb = b[key];
        const na = va === null || va === undefined, nb = vb === null || vb === undefined;
        if (na !== nb) return na ? 1 : -1; // 无值恒排末尾
        if (na) return a.pi - b.pi;
        const cmp = typeof va === 'string' ? va.localeCompare(vb, 'zh') : va - vb;
        return (cmp || a.pi - b.pi) * (cmp ? dir : 1);
      });
    }
    rowsData.forEach((rd) => {
      const f = rd.f;
      const c = rd.c;
      const tr = document.createElement('tr');
      const tdCb = document.createElement('td');
      const cb = document.createElement('input');
      cb.type = 'checkbox';
      cb.checked = isShown(f);
      cb.title = '在地图上显示/隐藏该点位';
      cb.addEventListener('change', () => {
        setShown(f, cb.checked);
        updateSelAll();
        renderMetrics();
        schedulePointVisRefresh();
      });
      tdCb.appendChild(cb);
      tr.appendChild(tdCb);
      const tdName = document.createElement('td');
      tdName.textContent = (f.properties && f.properties.name) || '（未命名）';
      tdName.title = tdName.textContent;
      tr.appendChild(tdName);
      const tdLng = document.createElement('td');
      tdLng.textContent = c ? c[0].toFixed(6) : '--';
      tr.appendChild(tdLng);
      const tdLat = document.createElement('td');
      tdLat.textContent = c ? c[1].toFixed(6) : '--';
      tr.appendChild(tdLat);
      tbody.appendChild(tr);
    });
    selAll.addEventListener('change', () => {
      const target = !pointFeats.every(isShown);
      pointFeats.forEach(f => setShown(f, target));
      tbody.querySelectorAll('input[type=checkbox]').forEach(cb => { cb.checked = target; });
      updateSelAll();
      renderMetrics();
      schedulePointVisRefresh();
    });
    table.appendChild(tbody);
    updateSelAll();
    wrap.appendChild(table);
    panel.appendChild(wrap);
  }

  // 操作按钮：标记点位条目只有 编辑点位 / 导出点位（不提供分析类与轨迹导出入口）
  const actions = document.createElement('div');
  actions.className = 'info-actions';
  const btnEdit = document.createElement('button');
  btnEdit.textContent = '编辑点位';
  btnEdit.addEventListener('click', () => openEditModal(id));
  const btnExport = document.createElement('button');
  btnExport.textContent = '导出点位';
  btnExport.addEventListener('click', () => openFmtModal(id, 'points'));
  actions.appendChild(btnEdit);
  actions.appendChild(btnExport);
  panel.appendChild(actions);
}

// 详情面板折叠状态（entryId → bool，会话内保持；缺省展开）
const panelCollapsed = {};

// 折叠/展开：只切 class 不重建 DOM（尺寸/滚动/表格内容原样保留）
function setPanelCollapsed(panel, id, collapsed) {
  panelCollapsed[id] = collapsed;
  panel.classList.toggle('collapsed', collapsed);
}

function renderInfoPanels() {
  const box = document.getElementById('info-panels');
  box.innerHTML = '';
  for (const id of selectedIds) {
    const e = entries.find(x => x.id === id);
    if (!e) continue;
    const panel = document.createElement('div');
    panel.className = 'info-panel';
    // 恢复该条目上次的自定义尺寸
    const saved = panelSizes[id];
    if (saved) {
      panel.style.width = saved.w + 'px';
      panel.style.height = saved.h + 'px';
      panel.style.maxHeight = 'none';
    }

    const header = document.createElement('div');
    header.className = 'info-header';
    const title = document.createElement('h4');
    title.textContent = e.name;
    title.title = e.name;
    const btnCollapse = document.createElement('button');
    btnCollapse.className = 'info-collapse';
    btnCollapse.textContent = '»';
    btnCollapse.title = '折叠面板（缩为右侧窄条）';
    btnCollapse.addEventListener('click', (ev) => {
      ev.stopPropagation();
      setPanelCollapsed(panel, id, true);
    });
    const btnClose = document.createElement('button');
    btnClose.className = 'info-close';
    btnClose.textContent = '×';
    btnClose.title = '关闭';
    btnClose.addEventListener('click', () => toggleSelect(id));
    header.appendChild(title);
    header.appendChild(btnCollapse);
    header.appendChild(btnClose);
    panel.appendChild(header);
    // 折叠态窄竖条（点击展开）；默认隐藏，.collapsed 时只显示它
    const strip = document.createElement('div');
    strip.className = 'info-strip';
    strip.title = '展开面板：' + e.name;
    const stripBtn = document.createElement('button');
    stripBtn.className = 'info-expand';
    stripBtn.textContent = '«';
    stripBtn.title = '展开面板';
    const stripName = document.createElement('span');
    stripName.className = 'strip-name';
    stripName.textContent = childDisplayName(e);
    strip.appendChild(stripBtn);
    strip.appendChild(stripName);
    strip.addEventListener('click', (ev) => {
      ev.stopPropagation();
      setPanelCollapsed(panel, id, false);
    });
    panel.appendChild(strip);
    if (panelCollapsed[id]) panel.classList.add('collapsed'); // 重绘后保持该条目折叠态

    // 标记点位条目：专用面板（逐点显隐表格 + 编辑点位/导出点位）
    if (e.isMarker) {
      buildMarkerPanelBody(panel, e, id);
      makePanelResizable(panel, id);
      box.appendChild(panel);
      continue;
    }

    const m = entryMetrics(e);
    const metrics = document.createElement('div');
    metrics.className = 'info-metrics';
    const fmtM = v => v === null || v === undefined ? '--' : Math.round(v) + ' m';
    metrics.innerHTML = m
      ? `距离 <b>${m.km.toFixed(1)} km</b> · 爬升 <b>${fmtM(m.ascent)}</b> · 下降 <b>${fmtM(m.descent)}</b>`
      : `距离 <b>--</b> · 爬升 <b>--</b> · 下降 <b>--</b>`;
    panel.appendChild(metrics);

    const lines = entryLines(e);
    const points = e.fc.features.filter(f => (f.geometry || {}).type === 'Point');
    // 归属过滤（v1.14.0）：线段详情只显示 共享点位 + 归属含本线段 的点位
    const visPoints = points.filter(f => pointVisibleForLineEntry(f, e));
    // 点位勾选状态（分析用）：默认勾选全部在轨迹上的点
    if (!e.analysisSel) {
      e.analysisSel = new Set();
      points.forEach((f, i) => {
        if (!lines.length) return;
        if (projectPointToTrack(e, f.geometry.coordinates, lines).offM <= 200) e.analysisSel.add(i);
      });
    }
    if (visPoints.length > 0) {
      const wrap = document.createElement('div');
      wrap.className = 'info-table-wrap';
      const table = document.createElement('table');
      const thead = document.createElement('thead');
      const headTr = document.createElement('tr');
      const thCb = document.createElement('th');
      const selAll = document.createElement('input');
      selAll.type = 'checkbox';
      selAll.title = '全选 / 取消全选（仅对轨迹上的点位生效）';
      thCb.appendChild(selAll);
      headTr.appendChild(thCb);
      // 排序状态记在条目上（重开面板保持）；默认 fc 自定义顺序（编辑弹窗拖排/文件加载顺序，
      // v1.17.0 起不再默认按距起点排），点击列头才按该列排序
      if (!e.pointSort) e.pointSort = { key: null, dir: 1 };
      const sortable = lines.length > 0; // 无轨迹线段时距离/海拔无意义，禁用排序
      const sortCols = [['name', '点位名'], ['dist', '距起点(km)'], ['ele', '海拔(m)']];
      for (const [key, label] of sortCols) {
        const th = document.createElement('th');
        th.textContent = label;
        if (sortable) {
          th.className = 'sortable';
          th.title = '点击切换排序';
          if (e.pointSort.key === key) {
            const ind = document.createElement('span');
            ind.className = 'sort-ind';
            ind.textContent = e.pointSort.dir === 1 ? '▲' : '▼';
            th.appendChild(ind);
          }
          th.addEventListener('click', () => {
            // 升序 → 降序 → 恢复默认（fc 自定义顺序）
            if (e.pointSort.key === key) {
              if (e.pointSort.dir === 1) e.pointSort.dir = -1;
              else e.pointSort = { key: null, dir: 1 };
            } else {
              e.pointSort = { key, dir: 1 };
            }
            renderInfoPanels();
          });
        } else {
          th.className = 'nosort';
        }
        headTr.appendChild(th);
      }
      thead.appendChild(headTr);
      table.appendChild(thead);
      const updateSelAll = () => {
        const enabled = Array.from(table.querySelectorAll('tbody input[type=checkbox]:not([disabled])'));
        const checked = enabled.filter(c => c.checked);
        selAll.checked = enabled.length > 0 && checked.length === enabled.length;
        selAll.indeterminate = checked.length > 0 && checked.length < enabled.length;
      };
      selAll.addEventListener('change', () => {
        const enabled = Array.from(table.querySelectorAll('tbody input[type=checkbox]:not([disabled])'));
        const target = enabled.every(c => c.checked) ? false : true;
        for (const cb of enabled) {
          if (cb.checked !== target) cb.click(); // 复用行内 change 逻辑（更新 analysisSel 与按钮态）
        }
        updateSelAll();
      });
      const tbody = document.createElement('tbody');
      // 先算出每行的投影数据（pi = 全量点位下标，analysisSel 对应关系不变），
      // 归属过滤后排序渲染（勾选状态绑定点位下标 pi，排序/归属不影响对应关系）
      const rowsData = visPoints.map((f) => {
        const pi = points.indexOf(f);
        const rd = {
          pi,
          name: (f.properties && f.properties.name) || '（未命名）',
          onTrack: false, distKm: null, ele: null,
        };
        if (lines.length) {
          const proj = projectPointToTrack(e, f.geometry.coordinates, lines);
          // 高程与分析表同口径：有剖面用剖面取值，保证两处一致
          if (e.profile && proj.offM <= 200) {
            proj.ele = profileAt(e.profile, proj.alongKm).ele;
          }
          if (proj.offM <= 200) {
            rd.onTrack = true;
            rd.distKm = proj.alongKm;
            rd.ele = proj.ele;
          }
        }
        return rd;
      });
      if (sortable && e.pointSort.key) {
        const { key, dir } = e.pointSort;
        const valOf = rd => key === 'name' ? rd.name : key === 'dist' ? rd.distKm : rd.ele;
        rowsData.sort((a, b) => {
          // 不在轨迹上的点恒排末尾（保持文件顺序）
          if (a.onTrack !== b.onTrack) return a.onTrack ? -1 : 1;
          if (!a.onTrack) return a.pi - b.pi;
          const va = valOf(a), vb = valOf(b);
          // 无值（海拔缺失）排末尾，与方向无关
          const na = va === null || va === undefined, nb = vb === null || vb === undefined;
          if (na !== nb) return na ? 1 : -1;
          if (na) return a.pi - b.pi;
          const c = typeof va === 'string' ? va.localeCompare(vb, 'zh') : va - vb;
          return (c || a.pi - b.pi) * (c ? dir : 1);
        });
      }
      for (const rd of rowsData) {
        const pi = rd.pi;
        const tr = document.createElement('tr');
        const tdCb = document.createElement('td');
        const cb = document.createElement('input');
        cb.type = 'checkbox';
        const tdName = document.createElement('td');
        tdName.textContent = rd.name;
        tdName.title = rd.name;
        const tdDist = document.createElement('td');
        const tdEle = document.createElement('td');
        if (!lines.length) {
          tdDist.textContent = '无轨迹线段';
          tdDist.className = 'off';
          tdDist.colSpan = 2;
        } else if (!rd.onTrack) {
          tdDist.textContent = '点位不在轨迹上';
          tdDist.className = 'off';
          tdDist.colSpan = 2;
        } else {
          tdDist.textContent = rd.distKm.toFixed(1);
          tdEle.textContent = rd.ele === null ? '--' : String(Math.round(rd.ele));
        }
        if (!lines.length || !rd.onTrack) {
          cb.disabled = true;
          cb.checked = false;
        } else {
          cb.checked = e.analysisSel.has(pi);
          cb.addEventListener('change', () => {
            if (cb.checked) e.analysisSel.add(pi); else e.analysisSel.delete(pi);
            analysisBtnState(panel, e, lines, points); // 就地更新按钮态，不整面板重绘
            updateSelAll();
          });
        }
        tdCb.appendChild(cb);
        tr.appendChild(tdCb);
        tr.appendChild(tdName);
        if (tdDist.colSpan === 2) {
          tr.appendChild(tdDist);
        } else {
          tr.appendChild(tdDist);
          tr.appendChild(tdEle);
        }
        tbody.appendChild(tr);
      }
      table.appendChild(tbody);
      updateSelAll();
      wrap.appendChild(table);
      panel.appendChild(wrap);
    }

    // 操作按钮：轨迹分析 / 用时分析 / 编辑点位 / 导出轨迹（各自操作本条目数据）
    const actions = document.createElement('div');
    actions.className = 'info-actions';
    const btnAnalysis = document.createElement('button');
    btnAnalysis.textContent = '轨迹分析';
    btnAnalysis.className = 'btn-needs-track';
    const checkedCount = points.filter((f, i) => e.analysisSel && e.analysisSel.has(i) &&
      pointVisibleForLineEntry(f, e)).length;
    const canAnalyze = lines.length > 0 && checkedCount > 0;
    if (!canAnalyze) {
      btnAnalysis.disabled = true;
      btnAnalysis.title = lines.length === 0
        ? '该条目没有轨迹线段，无法分析'
        : '请先勾选至少一个点位';
    } else {
      btnAnalysis.addEventListener('click', () => {
        // 分析须用重采样 DEM 剖面：未就绪时先算再开
        if (shouldUseProfile() && !e.profile && !e.profileFailed) {
          setStatus('正在计算轨迹剖面…', 'ok');
          ensureProfile(e).then(() => openAnalysisModal(id));
          return;
        }
        openAnalysisModal(id);
      });
    }
    actions.appendChild(btnAnalysis);
    const btnTime = document.createElement('button');
    btnTime.textContent = '用时分析';
    btnTime.className = 'btn-needs-track';
    if (!canAnalyze) {
      btnTime.disabled = true;
      btnTime.title = btnAnalysis.title;
    } else {
      btnTime.addEventListener('click', () => {
        if (shouldUseProfile() && !e.profile && !e.profileFailed) {
          setStatus('正在计算轨迹剖面…', 'ok');
          ensureProfile(e).then(() => openTimeModal(id));
          return;
        }
        openTimeModal(id);
      });
    }
    actions.appendChild(btnTime);
    const btnEdit = document.createElement('button');
    btnEdit.textContent = '编辑点位';
    btnEdit.addEventListener('click', () => openEditModal(id));
    const btnExport = document.createElement('button');
    btnExport.textContent = '导出轨迹';
    btnExport.addEventListener('click', () => openFmtModal(id));
    actions.appendChild(btnEdit);
    actions.appendChild(btnExport);
    panel.appendChild(actions);

    makePanelResizable(panel, id);
    box.appendChild(panel);
  }
  renderMapLegend(); // 面板重绘后重算其顶端位置（让位给图例）
}

// ==================== 点位编辑弹窗（距离驱动） ====================
const editModal = document.getElementById('edit-modal');
let editState = null; // {entryId, hasTrack, lines, lineKm[], rows:[{name,dist,lng,lat,ele,lineIdx,deleted}]}

// 沿线距离 d（km）处的坐标与高程（两端均有高程时插值）
function pointAtDistanceFull(entry, coords, d) {
  let acc = 0;
  for (let i = 1; i < coords.length; i++) {
    const seg = haversineKm(coords[i - 1], coords[i]);
    if (acc + seg >= d && seg > 0) {
      const t = (d - acc) / seg;
      const a = coords[i - 1], b = coords[i];
      const ea = getEle(entry, a), eb = getEle(entry, b);
      const ele = (ea !== null && eb !== null) ? ea + t * (eb - ea) : null;
      return { coord: [a[0] + (b[0] - a[0]) * t, a[1] + (b[1] - a[1]) * t], ele };
    }
    acc += seg;
  }
  const last = coords[coords.length - 1];
  return { coord: [last[0], last[1]], ele: getEle(entry, last) };
}

function openEditModal(entryId) {
  const e = entries.find(x => x.id === entryId);
  if (!e) return;
  const lines = entryLines(e);
  const lineKm = lines.map(c => lineLengthKm(c));
  const hasTrack = lines.length > 0 && lineKm.some(k => k > 0);
  const rows = [];
  for (const f of e.fc.features) {
    const g = f.geometry || {};
    if (g.type !== 'Point') continue;
    // v1.18.0：线段编辑弹窗只列出归属本线段的点位（只看归属，不看距离规则；
    // 其余点位从「标记点位」的编辑点位管理）
    if (hasTrack && !pointVisibleForLineEntry(f, e)) continue;
    const c = g.coordinates;
    const row = {
      name: (f.properties && f.properties.name) || '',
      lng: c[0], lat: c[1], ele: c.length >= 3 ? c[2] : '',
      dist: '', lineIdx: 0, deleted: false,
      photo: (f.properties && f.properties.photo) || '', // 挂接照片（绝对路径引用）
      photoUrl: (f.properties && f.properties.photoUrl) || '', // 远程照片原始 URL（KML 导出保留）
      hidden: !!(f.properties && f.properties.hidden),   // 逐点显隐（「显示」列，仅标记点位弹窗）
      type: (f.properties && typeof f.properties.type === 'string') ? f.properties.type : '', // 点位属性 type（v0.25.0）
      // 归属轨迹（v1.14.0）：空数组=全组共享
      tracks: (f.properties && Array.isArray(f.properties.tracks)) ? f.properties.tracks.slice() : [],
    };
    if (hasTrack) {
      // 初值：投影到最近线的沿线距离
      let bestLine = 0, bestOff = Infinity, bestAlong = 0;
      lines.forEach((lc, li) => {
        const p = projectPointToTrack(e, c, [lc]);
        if (p.offM < bestOff) { bestOff = p.offM; bestAlong = p.alongKm; bestLine = li; }
      });
      row.lineIdx = bestLine;
      // 四舍五入可能微超总长，钳回 [0, 总长]
      row.dist = Math.min(lineKm[bestLine], Math.max(0, Math.round(bestAlong * 1000) / 1000));
    }
    rows.push(row);
  }
  setMapPickMode(false); // 重置上次可能的选点状态（editState 尚为旧值，不会误恢复弹窗）
  editState = { entryId, hasTrack, lines, lineKm, rows, editSort: { key: null, dir: 1 }, trackNames: [] };
  // 归属：组内线段子项名列表（归属列仅标记点位弹窗且 ≥2 线段时显示；
  // 保存时多线段组写显式 tracks（含空数组）与「缺失」区分，防重新加载被自动推导覆盖）
  {
    const grp = groups.find(x => x.id === e.groupId);
    if (grp) {
      editState.trackNames = groupEntries(grp).filter(x => !x.isMarker).map(x => childDisplayName(x));
    }
  }
  document.getElementById('edit-modal-title').textContent = '编辑点位：' + e.name;
  document.getElementById('edit-track-hint').hidden = hasTrack;
  // 线段弹窗行过滤提示（v1.18.0）
  const attrHint = document.getElementById('edit-attr-hint');
  if (hasTrack) {
    attrHint.textContent = `仅显示归属本线段的 ${rows.length} 个点位，其余点位请从「标记点位」的编辑点位管理`;
    attrHint.hidden = false;
  } else {
    attrHint.hidden = true;
  }
  // 照片导入：有轨迹按 50m 吸附投影；无轨迹（标记点位）按 EXIF 坐标直接导入（v1.8.0 起启用）
  document.getElementById('edit-photo').disabled = false;
  document.getElementById('edit-photo-warn').hidden = true;
  // 「同时插入照片」勾选项：仅标记点位（无轨迹）编辑弹窗显示，默认不勾选
  document.getElementById('edit-photo-bind-wrap').hidden = hasTrack;
  document.getElementById('edit-photo-bind').checked = false;
  // 地图选点添加：仅无轨迹线段的条目（标记点位）可用
  document.getElementById('edit-map-pick').hidden = hasTrack;
  // 无轨迹（标记点位）精简列：名称/经度/纬度（可排序）/归属（多线段时）/删除；
  // 海拔读出后透明保留，不显示不编辑
  renderEditThead();
  renderEditRows();
  validateEditAll();
  clampModalSize(document.getElementById('edit-panel'), 640, 320);
  editModal.hidden = false;
}

// 距离驱动：按行内距离重算经纬度/海拔显示值
function rowComputedPos(row) {
  const coords = editState.lines[row.lineIdx];
  const ent = entries.find(x => x.id === editState.entryId);
  return pointAtDistanceFull(ent, coords, clampNum(row.dist, 0, editState.lineKm[row.lineIdx], 0));
}

// 编辑弹窗表头：线段（hasTrack）固定 6 列不变；标记点位（无轨迹）为
// 名称/经度/纬度（可点击排序，默认输入顺序）+ 归属（组内 ≥2 线段时，不排序）+ 删除
function renderEditThead() {
  const thead = document.getElementById('edit-thead');
  if (editState.hasTrack) {
    // 首列为拖动把手列（v1.17.0 拖拽排序）
    thead.innerHTML = '<tr><th></th><th>名称</th><th>类型</th><th>距起点 km</th><th>经度</th><th>纬度</th><th>海拔</th><th></th></tr>';
    return;
  }
  thead.innerHTML = '';
  const tr = document.createElement('tr');
  tr.appendChild(document.createElement('th')); // 拖动把手列
  // 「显示」列（v1.15.0，仅标记点位弹窗）：逐点显隐，初始取 properties.hidden；
  // 表头为三态全选框（v0.30.0）：全选 / 取消全选，半选表示部分显示
  const thShow = document.createElement('th');
  thShow.className = 'nosort';
  thShow.title = '全选 / 取消全选（勾选 = 地图上显示该点位，与详情面板逐点显隐同步）';
  const showAllLabel = document.createElement('label');
  showAllLabel.className = 'th-check';
  const showAll = document.createElement('input');
  showAll.type = 'checkbox';
  showAll.id = 'edit-show-all';
  showAll.addEventListener('change', () => {
    const rows = editState.rows.filter(r => !r.deleted);
    const target = rows.some(r => r.hidden); // 有隐藏 → 全部显示；已全部显示 → 全部隐藏
    for (const r of rows) r.hidden = !target;
    renderEditRows();
  });
  showAllLabel.appendChild(showAll);
  showAllLabel.appendChild(document.createTextNode('显示'));
  thShow.appendChild(showAllLabel);
  tr.appendChild(thShow);
  // 可排序列（名称/经度/纬度）：点击循环 升序 → 降序 → 默认顺序
  const appendSortTh = (key, label) => {
    const th = document.createElement('th');
    th.textContent = label;
    th.className = 'sortable';
    th.title = '点击切换排序';
    if (editState.editSort.key === key) {
      const ind = document.createElement('span');
      ind.className = 'sort-ind';
      ind.textContent = editState.editSort.dir === 1 ? '▲' : '▼';
      th.appendChild(ind);
    }
    th.addEventListener('click', () => {
      // 排序循环：升序 → 降序 → 恢复默认顺序（回到默认后拖拽把手恢复可用）
      if (editState.editSort.key === key) {
        if (editState.editSort.dir === 1) editState.editSort.dir = -1;
        else editState.editSort = { key: null, dir: 1 };
      } else {
        editState.editSort = { key, dir: 1 };
      }
      renderEditThead();
      renderEditRows();
    });
    tr.appendChild(th);
  };
  appendSortTh('name', '名称');
  // 类型列（v0.25.0）：点位属性，下拉选项来自设置中勾选的类型；
  // 列序必须与行渲染一致（名称 → 类型 → 经度 → 纬度），否则表头与单元格错位
  const thType = document.createElement('th');
  thType.textContent = '类型';
  thType.className = 'nosort';
  thType.title = '点位属性（GPX <type>）；可选类型在设置中勾选';
  tr.appendChild(thType);
  appendSortTh('lng', '经度');
  appendSortTh('lat', '纬度');
  if (editState.trackNames.length >= 2) {
    // 归属列（v1.14.2）：每条轨迹独立一列，列头写轨迹名、可点击排序
    //（勾选该轨迹的点位排前/后切换，与其他列同一交互；全部不勾=共享）
    for (const tn of editState.trackNames) {
      const th = document.createElement('th');
      th.textContent = tn;
      th.className = 'sortable';
      th.title = `归属「${tn}」：勾选 = 属于该轨迹；全部不勾 = 全组共享（点击排序）`;
      const key = 'attr:' + tn;
      if (editState.editSort.key === key) {
        const ind = document.createElement('span');
        ind.className = 'sort-ind';
        ind.textContent = editState.editSort.dir === 1 ? '▲' : '▼';
        th.appendChild(ind);
      }
      th.addEventListener('click', () => {
        // 同样循环：升序 → 降序 → 恢复默认顺序
        if (editState.editSort.key === key) {
          if (editState.editSort.dir === 1) editState.editSort.dir = -1;
          else editState.editSort = { key: null, dir: 1 };
        } else {
          editState.editSort = { key, dir: 1 };
        }
        renderEditThead();
        renderEditRows();
      });
      tr.appendChild(th);
    }
  }
  tr.appendChild(document.createElement('th'));
  thead.appendChild(tr);
}

function renderEditRows() {
  // 渲染异常不能静默：否则会出现「点了添加但表格没变化」这类无迹可查的问题
  try {
    renderEditRowsInner();
  } catch (e) {
    setStatus('行渲染失败：' + ((e && e.message) || e), 'warn');
    if (window.console && console.error) console.error('renderEditRows', e);
  }
}

// 类型下拉（v0.25.0）：选项 = 设置中勾选的类型；点位已有但未勾选的类型也保留一项，
// 避免编辑时把旧值悄悄清空（显示为「已停用」）。
function editTypeCell(row) {
  const td = document.createElement('td');
  const sel = document.createElement('select');
  sel.className = 'edit-type-select';
  sel.title = '点位属性（GPX <type>）';
  const optNone = document.createElement('option');
  optNone.value = '';
  optNone.textContent = '（未设置）';
  sel.appendChild(optNone);
  const enabled = enabledPointTypes();
  const shown = enabled.slice();
  if (row.type && !shown.includes(row.type)) shown.push(row.type);
  for (const t of shown) {
    const opt = document.createElement('option');
    opt.value = t;
    const d = pointTypeDef(t);
    opt.textContent = d ? `${d.zh} ${d.en}` : t;
    if (!enabled.includes(t)) opt.textContent += '（已停用）';
    sel.appendChild(opt);
  }
  sel.value = row.type || '';
  sel.addEventListener('change', () => { row.type = sel.value; });
  td.appendChild(sel);
  return td;
}

// 「显示」列表头全选框状态同步（三态：全显=勾选 / 全隐=不勾 / 部分=半选）
function updateEditShowAll() {
  const all = document.getElementById('edit-show-all');
  if (!all || !editState) return; // 线段弹窗无此列
  const rows = editState.rows.filter(r => !r.deleted);
  const shown = rows.filter(r => !r.hidden).length;
  all.checked = rows.length > 0 && shown === rows.length;
  all.indeterminate = shown > 0 && shown < rows.length;
}

function renderEditRowsInner() {
  const tbody = document.getElementById('edit-tbody');
  tbody.innerHTML = '';
  const hasTrack = editState.hasTrack;
  // 标记点位弹窗排序：只影响显示顺序，行内 input 仍按 data-row 绑定 editState.rows 原索引
  let order = editState.rows.map((_, i) => i).filter(i => !editState.rows[i].deleted);
  if (!hasTrack && editState.editSort.key) {
    const { key, dir } = editState.editSort;
    const isAttr = key.startsWith('attr:');
    const attrName = isAttr ? key.slice(5) : null;
    order.sort((a, b) => {
      const ra = editState.rows[a], rb = editState.rows[b];
      if (isAttr) {
        // 归属列排序：勾选该轨迹的排前（升序）/排后（降序）
        const ha = (ra.tracks || []).includes(attrName), hb = (rb.tracks || []).includes(attrName);
        if (ha !== hb) return (ha ? -1 : 1) * dir;
        return a - b;
      }
      const va = ra[key], vb = rb[key];
      const na = va === '' || va === null || va === undefined;
      const nb = vb === '' || vb === null || vb === undefined;
      if (na !== nb) return na ? 1 : -1;
      if (na) return a - b;
      const c = (key === 'name') ? String(va).localeCompare(String(vb), 'zh')
        : (parseFloat(va) - parseFloat(vb));
      return (c || a - b) * (c ? dir : 1);
    });
  }
  for (const i of order) {
    const row = editState.rows[i];
    const tr = document.createElement('tr');
    tr.dataset.row = i;
    // 拖动把手列（v1.17.0）：只有按住把手才触发拖拽；列排序激活时禁用
    const tdGrip = document.createElement('td');
    tdGrip.className = 'edit-grip-cell';
    const grip = document.createElement('span');
    grip.className = 'edit-grip';
    grip.textContent = '⠿';
    if (editState.editSort && editState.editSort.key) {
      grip.classList.add('disabled');
      grip.title = '点击列名恢复默认顺序后可拖动';
    } else {
      grip.title = '按住拖动调整顺序';
      grip.addEventListener('pointerdown', ev => editRowPointerDown(ev, i));
    }
    tdGrip.appendChild(grip);
    tr.appendChild(tdGrip);
    // 「显示」复选框（仅标记点位弹窗；勾选状态保存即写回 properties.hidden）
    if (!hasTrack) {
      const tdShow = document.createElement('td');
      tdShow.className = 'attr-cell';
      const cbShow = document.createElement('input');
      cbShow.type = 'checkbox';
      cbShow.checked = !row.hidden;
      cbShow.title = '在地图上显示/隐藏该点位';
      cbShow.addEventListener('change', () => { row.hidden = !cbShow.checked; updateEditShowAll(); });
      tdShow.appendChild(cbShow);
      tr.appendChild(tdShow);
    }
    // 名称（可编辑）
    tr.appendChild(editCell(row, i, 'name', false));
    // 类型（点位属性；标记点位与线段弹窗都可用）
    tr.appendChild(editTypeCell(row));
    if (hasTrack) {
      // 距起点 km（可编辑，距离驱动）
      tr.appendChild(editCell(row, i, 'dist', false));
      // 经度/纬度/海拔：只读（距离驱动实时重算）
      const pos = rowComputedPos(row);
      for (const [key, val] of [['lng', pos.coord[0]], ['lat', pos.coord[1]], ['ele', pos.ele]]) {
        const td = document.createElement('td');
        const input = document.createElement('input');
        input.value = val === null || val === '' ? '--' : (typeof val === 'number' ? Math.round(val * 1e6) / 1e6 : val);
        input.readOnly = true;
        input.className = 'readonly';
        input.dataset.row = i;
        input.dataset.key = key;
        td.appendChild(input);
        tr.appendChild(td);
      }
    } else {
      // 无轨迹（标记点位）：精简列，只编辑经度/纬度（海拔透明保留不显示）
      tr.appendChild(editCell(row, i, 'lng', false));
      tr.appendChild(editCell(row, i, 'lat', false));
      // 归属轨迹列（每条轨迹独立一列一个复选框；全不勾=共享）
      if (editState.trackNames.length >= 2) {
        if (!Array.isArray(row.tracks)) row.tracks = []; // 兜底：新建行必须可渲染
        for (const tn of editState.trackNames) {
          const tdAttr = document.createElement('td');
          tdAttr.className = 'attr-cell';
          const cb = document.createElement('input');
          cb.type = 'checkbox';
          cb.checked = row.tracks.includes(tn);
          cb.title = tn;
          cb.addEventListener('change', () => {
            if (cb.checked) row.tracks = [...new Set([...row.tracks, tn])];
            else row.tracks = row.tracks.filter(x => x !== tn);
          });
          tdAttr.appendChild(cb);
          tr.appendChild(tdAttr);
        }
      }
    }
    // 删除 + 挂接照片（📷；已有照片时可替换/去除）
    const tdDel = document.createElement('td');
    tdDel.style.whiteSpace = 'nowrap';
    const pbtn = document.createElement('button');
    pbtn.className = 'edit-photo-btn' + (row.photo ? ' has-photo' : '');
    pbtn.textContent = '📷';
    pbtn.title = row.photo
      ? '照片：' + String(row.photo).split('/').pop() + '（点击替换）'
      : '挂接照片（jpg/jpeg/png/heic，一点一张）';
    pbtn.addEventListener('click', async () => {
      if (!window.go || !window.go.main || !window.go.main.App || !window.go.main.App.PickImageFile) return;
      const p = await window.go.main.App.PickImageFile();
      if (p) { row.photo = p; row.photoUrl = ''; renderEditRows(); }
    });
    tdDel.appendChild(pbtn);
    if (row.photo) {
      const clr = document.createElement('button');
      clr.className = 'edit-del edit-photo-clear';
      clr.textContent = '×';
      clr.title = '去除照片';
      clr.addEventListener('click', () => { row.photo = ''; row.photoUrl = ''; renderEditRows(); });
      tdDel.appendChild(clr);
    }
    const del = document.createElement('button');
    del.className = 'edit-del';
    del.textContent = '×';
    del.title = '删除该点位';
    del.addEventListener('click', () => { row.deleted = true; renderEditRows(); validateEditAll(); });
    tdDel.appendChild(del);
    tr.appendChild(tdDel);
    tbody.appendChild(tr);
  }
  updateEditShowAll(); // 行重绘/删除后同步表头全选框三态
}

// ---------- 编辑弹窗行拖拽排序（v1.17.0，Pointer Events 自绘，不用 HTML5 DnD） ----------
// 参照收藏内部移动的 Pointer Events 模式：pointerdown 记起点 → pointermove 超 6px 进入拖动
// （插入位置指示线）→ pointerup 落定重排 editState.rows。行对象整体移动，行属性不串行。
let editRowDrag = null; // {rowIdx, pointerId, dragging}

function editRowPointerDown(ev, rowIdx) {
  if (ev.button !== 0) return;
  ev.preventDefault(); // 防拖动选中文本
  editRowDrag = { rowIdx, pointerId: ev.pointerId, dragging: false, startX: ev.clientX, startY: ev.clientY };
}

function clearEditRowDragOver() {
  document.querySelectorAll('#edit-tbody tr.drag-over-top, #edit-tbody tr.drag-over-bottom')
    .forEach(el => el.classList.remove('drag-over-top', 'drag-over-bottom'));
}

document.addEventListener('pointermove', ev => {
  const d = editRowDrag;
  if (!d || ev.pointerId !== d.pointerId) return;
  if (!d.dragging) {
    if (Math.hypot(ev.clientX - d.startX, ev.clientY - d.startY) < 6) return; // 阈值内视为点击
    d.dragging = true;
    document.body.classList.add('edit-row-dragging'); // 拖动期间防文本选择
  }
  clearEditRowDragOver();
  const el = document.elementFromPoint(ev.clientX, ev.clientY);
  const tr = el && el.closest('#edit-tbody tr');
  if (!tr) return;
  const rect = tr.getBoundingClientRect();
  // 上半插到该行之前，下半插到之后
  tr.classList.add(ev.clientY < rect.top + rect.height / 2 ? 'drag-over-top' : 'drag-over-bottom');
});

document.addEventListener('pointerup', ev => {
  const d = editRowDrag;
  if (!d || ev.pointerId !== d.pointerId) return;
  editRowDrag = null;
  document.body.classList.remove('edit-row-dragging');
  if (!d.dragging) return;
  const el = document.elementFromPoint(ev.clientX, ev.clientY);
  const tr = el && el.closest('#edit-tbody tr');
  const insertBefore = tr && tr.classList.contains('drag-over-top');
  const targetIdx = tr ? parseInt(tr.dataset.row, 10) : NaN;
  clearEditRowDragOver();
  if (!tr || isNaN(targetIdx) || targetIdx === d.rowIdx) return;
  if (!editState) return;
  // 落定重排：行对象整体移动（hidden/归属/照片等行属性随行）
  const rows = editState.rows;
  const [moved] = rows.splice(d.rowIdx, 1);
  let to = targetIdx;
  if (d.rowIdx < targetIdx) to--; // 先删后插的索引位移
  if (!insertBefore) to++;
  rows.splice(to, 0, moved);
  renderEditRows();
  validateEditAll();
});
document.addEventListener('pointercancel', () => {
  editRowDrag = null;
  document.body.classList.remove('edit-row-dragging');
  clearEditRowDragOver();
});

function editCell(row, i, key) {
  const td = document.createElement('td');
  const input = document.createElement('input');
  input.value = row[key];
  input.dataset.row = i;
  input.dataset.key = key;
  input.addEventListener('input', () => {
    row[key] = input.value;
    if (key === 'dist' && editState.hasTrack) {
      // 实时重算该行经纬度/海拔
      if (!isNaN(parseFloat(row.dist))) {
        const pos = rowComputedPos(row);
        const tr = input.closest('tr');
        const ro = tr.querySelectorAll('input.readonly');
        ro[0].value = Math.round(pos.coord[0] * 1e6) / 1e6;
        ro[1].value = Math.round(pos.coord[1] * 1e6) / 1e6;
        ro[2].value = pos.ele === null ? '--' : Math.round(pos.ele);
      }
    }
    validateEditAll();
  });
  td.appendChild(input);
  return td;
}

function validateEditAll() {
  if (!editState) return false;
  let ok = true;
  document.querySelectorAll('#edit-tbody tr').forEach(tr => {
    const i = parseInt(tr.querySelector('input').dataset.row, 10);
    const row = editState.rows[i];
    tr.querySelectorAll('input').forEach(input => {
      const key = input.dataset.key;
      if (!key || key === 'name' || input.readOnly || input.disabled) return;
      const v = String(input.value).trim();
      let valid;
      if (key === 'dist') {
        const n = parseFloat(v);
        valid = !isNaN(n) && n >= 0 && n <= editState.lineKm[row.lineIdx];
      } else if (key === 'ele') {
        valid = v === '' || !isNaN(parseFloat(v));
      } else {
        const n = parseFloat(v);
        valid = !isNaN(n) && (key === 'lng' ? (n >= -180 && n <= 180) : (n >= -90 && n <= 90));
      }
      input.classList.toggle('invalid', !valid);
      if (!valid) ok = false;
    });
  });
  document.getElementById('edit-warn').hidden = ok;
  document.getElementById('edit-ok').disabled = !ok;
  return ok;
}

document.getElementById('edit-add').addEventListener('click', () => {
  if (!editState) return;
  if (editState.hasTrack) {
    // 默认距离：轨迹中点
    editState.rows.push({ name: '新点位', dist: Math.round(editState.lineKm[0] / 2 * 1000) / 1000,
      lng: '', lat: '', ele: '', lineIdx: 0, deleted: false, isNew: true, tracks: [] });
  } else {
    const c = map.getCenter();
    editState.rows.push({ name: '新点位', dist: '',
      lng: Math.round(c.lng * 1e6) / 1e6, lat: Math.round(c.lat * 1e6) / 1e6, ele: '', lineIdx: 0, deleted: false, isNew: true, tracks: [] });
  }
  renderEditRows();
  validateEditAll();
  scrollEditRowsToEnd();
});

// 从照片中获取点位：原生多选 → EXIF GPS。
// 有轨迹：与当前编辑轨迹最短距离 ≤50m 才导入（投影到轨迹最近位置，距起点距离驱动，与手动添加同口径）；
// 无轨迹（标记点位，v1.8.0 起）：直接以照片 EXIF 经纬度添加，不吸附/不投影/不查 50m，不设置海拔。
document.getElementById('edit-photo').addEventListener('click', async () => {
  if (!editState) return;
  if (!window.go || !window.go.main || !window.go.main.App) {
    setStatus('浏览器调试模式不支持（无 Go 绑定）', 'warn');
    return;
  }
  const e = entries.find(x => x.id === editState.entryId);
  if (!e) return;
  let items;
  try {
    items = JSON.parse(await window.go.main.App.PickPhotos());
  } catch (err) {
    setStatus('读取照片失败: ' + (err.message || err), 'warn');
    return;
  }
  if (!items || !items.length) return; // 取消选择：无提示
  let okCount = 0;
  const fails = [];
  for (const it of items) {
    if (it.error) {
      fails.push(`${it.name}：${it.error}`);
      continue;
    }
    if (!editState.hasTrack) {
      // 标记点位：任意坐标直接导入（文件名作点名，海拔留空）；
      // 勾选「同时插入照片」时把照片路径绑定到 properties.photo（与手动 📷 挂接同一机制）
      const bindPhoto = document.getElementById('edit-photo-bind').checked;
      editState.rows.push({
        name: it.name || '照片点位', dist: '',
        lng: it.lng, lat: it.lat, ele: '', lineIdx: 0, deleted: false, isNew: true,
        photo: bindPhoto ? (it.path || '') : '',
        tracks: [], // 同选点行：归属列需要数组，避免渲染异常
      });
      okCount++;
      continue;
    }
    // 全部线段取最近投影（多线段条目沿用实际归属），严格 50m（不用详情面板 200m 规则）
    let best = null, bestLine = 0;
    editState.lines.forEach((lc, li) => {
      const p = projectPointToTrack(e, [it.lng, it.lat], [lc]);
      if (p && (!best || p.offM < best.offM)) { best = p; bestLine = li; }
    });
    if (!best || best.offM > 50) {
      fails.push(`${it.name}：偏离轨迹 ${best ? Math.round(best.offM) : '?'}m，超过 50m 限制`);
      continue;
    }
    editState.rows.push({
      name: it.name || '照片点位',
      // 距起点距离钳回 [0, 线长]；经纬度/海拔由距离驱动实时重算（只读）
      dist: Math.min(editState.lineKm[bestLine], Math.max(0, Math.round(best.alongKm * 1000) / 1000)),
      lng: '', lat: '', ele: '', lineIdx: bestLine, deleted: false, isNew: true, tracks: [],
    });
    okCount++;
  }
  renderEditRows();
  validateEditAll();
  // 汇总：状态栏一行 + 弹窗警告区列各项失败原因（避免逐张 alert）
  const warnEl = document.getElementById('edit-photo-warn');
  if (fails.length) {
    warnEl.textContent = `照片导入：成功 ${okCount} 张，失败 ${fails.length} 张——` + fails.join('；');
    warnEl.hidden = false;
    setStatus(`照片点位导入 ${okCount}/${items.length}，${fails.length} 张未导入（详见编辑弹窗警告）`, 'warn');
  } else {
    warnEl.hidden = true;
    setStatus(`照片点位全部导入成功（${okCount} 张）`, 'ok');
  }
});

// ---------- 地图选点添加（编辑点位弹窗 · 无轨迹条目） ----------
// 进入后暂时隐藏编辑弹窗，地图十字光标 + 顶部提示条；点击地图把经纬度加入编辑表，
// 支持连续添加；退出（按钮/ESC）后回到弹窗，保存前仍可修改。
let mapPickMode = false;
let mapPickCount = 0;
let pickMarkers = []; // 本次选点会话的临时标记：[{row, marker}]

// 清除本次选点的全部临时标记（退出选点/关闭编辑弹窗时调用）
function clearPickMarkers() {
  for (const p of pickMarkers) p.marker.remove();
  pickMarkers = [];
  mapPickCount = 0;
}

// 点击地图落点：放一个统一红色的大号临时标记，右上角 × 取消这条选点
function addPickMarker(row, lngLat) {
  const el = document.createElement('div');
  el.className = 'pick-marker';
  el.style.pointerEvents = 'auto'; // MapLibre 的 marker 容器默认可能吞掉指针事件
  el.title = '本次选点（点 × 取消）';
  const dot = document.createElement('span');
  dot.className = 'pick-dot';
  el.appendChild(dot);
  const x = document.createElement('button');
  x.type = 'button';
  x.className = 'pick-x';
  x.textContent = '×';
  x.title = '取消这个选点';
  el.appendChild(x); // 必须挂上，否则只显示圆点、看不到 ×
  x.addEventListener('click', (ev) => {
    ev.preventDefault();
    ev.stopPropagation();
    const i = editState ? editState.rows.indexOf(row) : -1;
    if (i >= 0) editState.rows.splice(i, 1); // 连数据行一起撤销，不只是删图标
    const j = pickMarkers.findIndex(p => p.row === row);
    if (j >= 0) {
      pickMarkers[j].marker.remove();
      pickMarkers.splice(j, 1);
    }
    mapPickCount = pickMarkers.length;
    updateMapPickHint();
  });
  el.addEventListener('click', (ev) => ev.stopPropagation());
  const marker = new maplibregl.Marker({ element: el, anchor: 'center' })
    .setLngLat(lngLat)
    .addTo(map);
  pickMarkers.push({ row, marker });
  mapPickCount = pickMarkers.length;
}

function updateMapPickHint() {
  document.getElementById('map-pick-hint').textContent = mapPickCount
    ? `地图选点中：已添加 ${mapPickCount} 个点位（保存前可修改），ESC 或按钮退出`
    : '地图选点中：点击地图添加点位（可连续添加），ESC 或按钮退出';
}

// 新增行后把表格滚到末尾：否则新行落在可视区外，看起来像「点了没反应」
function scrollEditRowsToEnd() {
  requestAnimationFrame(() => {
    const tbody = document.getElementById('edit-tbody');
    const last = tbody && tbody.lastElementChild;
    if (last && last.scrollIntoView) last.scrollIntoView({ block: 'nearest' });
  });
}

function setMapPickMode(on) {
  const want = !!on && !!editState && !editState.hasTrack;
  mapPickMode = want;
  const bar = document.getElementById('map-pick-bar');
  if (mapPickMode) {
    clearPickMarkers();
    editModal.hidden = true; // 全屏 overlay 会挡住地图点击，选点期间暂隐藏
    bar.hidden = false;
    map.getCanvas().style.cursor = 'crosshair';
    map.doubleClickZoom.disable();
    document.getElementById('map-pick-hint').textContent =
      '地图选点中：点击地图添加点位（可连续添加），ESC 或按钮退出';
  } else {
    clearPickMarkers();
    bar.hidden = true;
    map.getCanvas().style.cursor = '';
    map.doubleClickZoom.enable();
    // 编辑会话仍在进行（弹窗只是选点时暂隐藏）则恢复显示
    if (editState && editModal.hidden) {
      editModal.hidden = false;
      renderEditRows();
      validateEditAll();
      scrollEditRowsToEnd(); // 选点新增的行在末尾，滚过去才看得见
    }
  }
}

document.getElementById('edit-map-pick').addEventListener('click', () => setMapPickMode(true));
document.getElementById('map-pick-exit').addEventListener('click', () => setMapPickMode(false));

map.on('click', (e) => {
  if (!mapPickMode || !editState) return;
  const lng = Math.round(e.lngLat.lng * 1e6) / 1e6;
  const lat = Math.round(e.lngLat.lat * 1e6) / 1e6;
  const row = {
    name: '新点位', dist: '',
    lng, lat,
    ele: '', lineIdx: 0, deleted: false, isNew: true,
    tracks: [], // 归属轨迹列需要数组，缺了会让 renderEditRows 抛异常、行渲染不出来
  };
  editState.rows.push(row);
  addPickMarker(row, [lng, lat]);
  updateMapPickHint();
});

document.getElementById('edit-ok').addEventListener('click', () => {
  if (!editState || !validateEditAll()) return;
  const e = entries.find(x => x.id === editState.entryId);
  if (!e) return;
  // 新增行归属（v1.15.1）：让用户新增的点位能参与详情/分析——
  // 线段弹窗新增：自动归属本线段（本来就按距离吸附在该轨迹上）；
  // 标记点位弹窗新增：按 50m 规则对组内全部线段子项推导（可多条；都不在 50m 内=共享）。
  // 已有行（isNew 未标记）tracks 完全不动。与 v1.15.0「文件加载不推导」不冲突：
  // 那条针对文件解析，这里针对用户主动新增。
  const gForDerive = groups.find(x => x.id === e.groupId);
  const groupLineEntries = gForDerive ? groupEntries(gForDerive).filter(x => !x.isMarker) : [e];
  for (const r of editState.rows) {
    if (!r.isNew || r.deleted) continue;
    if (editState.hasTrack) {
      const tn = entryTrackName(e);
      if (tn) r.tracks = [tn];
    } else {
      const hits = [];
      const lng = parseFloat(r.lng), lat = parseFloat(r.lat);
      if (!isNaN(lng) && !isNaN(lat)) {
        for (const le of groupLineEntries) {
          const tn = entryTrackName(le);
          if (!tn) continue;
          const lines = entryLines(le);
          if (lines.length && projectPointToTrack(le, [lng, lat], lines).offM <= 50) hits.push(tn);
        }
      }
      r.tracks = hits;
    }
  }
  // 行 → feature（归属/照片/hidden 随行；hasTrack 吸附轨迹，无轨迹直接用经纬度）
  const editRowToFeature = (r) => {
    let c;
    if (editState.hasTrack) {
      const pos = rowComputedPos(r); // 吸附到轨迹
      c = [Math.round(pos.coord[0] * 1e7) / 1e7, Math.round(pos.coord[1] * 1e7) / 1e7];
      if (pos.ele !== null) c.push(Math.round(pos.ele * 10) / 10);
    } else {
      c = [parseFloat(r.lng), parseFloat(r.lat)];
      // 海拔透明保留：从原数据读出、界面不显示不编辑，保存时原样写回
      if (String(r.ele).trim() !== '') c.push(parseFloat(r.ele));
    }
    const props = { name: r.name, source: 'edited' };
    if (r.type) props.type = r.type; // 点位属性 type（v0.25.0），随 feature 存进会话覆盖层
    if (r.photo) props.photo = r.photo; // 挂接照片路径，随后组同步自然传播
    if (r.photoUrl) props.photoUrl = r.photoUrl; // 本地预览缓存不改变 KML 的远程照片引用
    if (r.hidden) props.hidden = true; // 逐点显隐（v1.15.0「显示」列勾选为准；线段弹窗透明保留原值）
    // 归属轨迹（v1.14.2）：多线段组即使全不勾也写空数组 tracks:[]
    //（与「缺失」区分——缺失会在下次加载时被 50m 自动推导覆盖，空数组=显式共享）
    if (editState.trackNames.length >= 2) props.tracks = r.tracks || [];
    else if (r.tracks && r.tracks.length) props.tracks = r.tracks;
    return {
      type: 'Feature',
      geometry: { type: 'Point', coordinates: c },
      properties: props,
    };
  };
  let newPoints;
  if (editState.hasTrack) {
    // v1.18.0 槽位合并：线段弹窗 rows 只是归属本线段的子集——遍历原 fc 点位，
    // 归属本线段的槽位按弹窗 rows 的新顺序依次填入编辑后的行（拖排结果据此进入全局顺序；
    // 删除的行不在队列中，后续行前移补位，内容不串位）；不归属本线段的点位原样保留、
    // 位置不动；剩余新增行（isNew）追加末尾
    newPoints = [];
    const queue = editState.rows.filter(r => !r.isNew && !r.deleted);
    let qi = 0;
    for (const f of e.fc.features) {
      const fg = f.geometry || {};
      if (fg.type !== 'Point') continue;
      if (!pointVisibleForLineEntry(f, e)) {
        newPoints.push(f); // 不归属本线段：原样保留
        continue;
      }
      if (qi < queue.length) newPoints.push(editRowToFeature(queue[qi++]));
      // 队列用尽 → 该槽位的行已被删除，从全量移除
    }
    for (const r of editState.rows) {
      if (r.isNew && !r.deleted) newPoints.push(editRowToFeature(r)); // 新增行追加末尾
    }
  } else {
    newPoints = editState.rows.filter(r => !r.deleted).map(editRowToFeature);
  }
  // v1.8.0 同组点位共享：新点位集合同步到同 group 全部兄弟子项（替换各 fc 的
  // Point features，保留线 features；hidden/photo/tracks 已在 newPoints 内，
  // 深拷贝各一份，fc 仍自包含，导出/分析等读取逻辑不变）
  const g = groups.find(x => x.id === e.groupId);
  const targets = g ? groupEntries(g) : [e];
  for (const sib of targets) {
    const synced = JSON.parse(JSON.stringify(newPoints));
    sib.fc = {
      type: 'FeatureCollection',
      features: sib.fc.features.filter(f => (f.geometry || {}).type !== 'Point').concat(synced),
    };
  }
  editState = null;
  editModal.hidden = true;
  // 编辑结果持久化到会话缓存（v1.14.2）：点位覆盖层（含 hidden/photo/tracks），
  // 重启恢复后归属/照片/显隐等编辑不丢
  if (g && g.cached && window.go && window.go.main && window.go.main.App && window.go.main.App.SessionUpdatePoints) {
    const pts = e.fc.features.filter(f => (f.geometry || {}).type === 'Point');
    window.go.main.App.SessionUpdatePoints(g.identity || g.sourcePath, JSON.stringify(pts))
      .catch(err => setStatus('会话缓存保存失败: ' + (err.message || err), 'warn'));
  }
  refreshData(map);
  renderSidebar();
  renderInfoPanels();
  refreshStatus();
});

document.getElementById('edit-cancel').addEventListener('click', () => {
  editState = null;
  editModal.hidden = true;
});

// ==================== 导出轨迹 / 导出点位 ====================
const fmtModal = document.getElementById('fmt-modal');
let fmtEntryId = null;
let fmtKind = 'track'; // 'track' 导出轨迹 / 'points' 导出点位

function openFmtModal(entryId, kind) {
  fmtEntryId = entryId;
  fmtKind = kind === 'points' ? 'points' : 'track';
  document.getElementById('fmt-title').textContent = fmtKind === 'points' ? '导出点位' : '导出轨迹';
  // 同组子项勾选列表（侧栏同款短名）：默认只勾打开对话框的子项；
  // 无 group 或组内仅自己时列表只有一项且勾选（行为与旧版一致）
  const e = entries.find(x => x.id === entryId);
  const g = e && groups.find(x => x.id === e.groupId);
  const siblings = g ? groupEntries(g) : (e ? [e] : []);
  const box = document.getElementById('fmt-children');
  box.innerHTML = '';
  // 点位范围单选（v1.19.0）：仅从线段子项打开且勾选标记点位子项时显示，默认「仅归属本线段」
  const isLineEntry = !!(e && !e.isMarker);
  const markerEntry = siblings.find(ce => ce.isMarker);
  const scopeEl = document.getElementById('fmt-scope');
  document.querySelector('#fmt-scope input[value="own"]').checked = true;
  const refreshBtnState = () => {
    const any = !!box.querySelector('input[type=checkbox]:checked');
    document.getElementById('fmt-kml').disabled = !any;
    document.getElementById('fmt-gpx').disabled = !any;
    // 单选显隐：标记点位子项勾选时可用，未勾选隐藏
    const markerChecked = !!markerEntry &&
      box.querySelector(`input[data-entry-id="${markerEntry.id}"]:checked`);
    scopeEl.hidden = !(isLineEntry && markerChecked);
    // KMZ 选项仅在勾选内容中存在带 photo 的点位时出现（联动过滤后集合）
    const n = buildExportFC().features.filter(f => photoPathOf(f)).length;
    document.getElementById('fmt-kmz').hidden = n === 0;
  };
  for (const ce of siblings) {
    const label = document.createElement('label');
    const cb = document.createElement('input');
    cb.type = 'checkbox';
    // 导出轨迹时默认连带勾选「标记点位」（点位范围默认仅归属本线段）；导出点位时只勾自己
    cb.checked = ce.id === entryId || (fmtKind === 'track' && ce.isMarker);
    cb.dataset.entryId = ce.id;
    cb.addEventListener('change', refreshBtnState);
    label.appendChild(cb);
    const nm = document.createElement('span');
    nm.textContent = childDisplayName(ce);
    nm.title = ce.name;
    label.appendChild(nm);
    box.appendChild(label);
  }
  scopeEl.querySelectorAll('input[type=radio]').forEach(r =>
    r.addEventListener('change', refreshBtnState));
  refreshBtnState();
  fmtModal.hidden = false;
}
document.getElementById('fmt-cancel').addEventListener('click', () => {
  fmtEntryId = null;
  fmtModal.hidden = true;
});

function withKmlExportStyle(f, e) {
  const nf = JSON.parse(JSON.stringify(f));
  nf.properties = nf.properties || {};
  if (e.isMarker) {
    const labelColor = (e.style && (e.style.labelColor || e.style.color)) || '#ff5722';
    const rawType = typeof nf.properties.type === 'string' ? nf.properties.type : '';
    const ptype = rawType && pointTypeDef(rawType) ? rawType : DEFAULT_PTYPE_ICON;
    nf.properties._kmlLabelColor = labelColor;
    nf.properties._kmlIconColor = e.style && e.style.iconDefaultColor ? pointTypeColor(ptype) : labelColor;
  } else {
    nf.properties._kmlLineColor = (e.style && e.style.color) || e.color || '#ff5722';
    nf.properties._kmlLineWidth = (e.style && e.style.lineWidth) || 3;
    nf.properties._kmlLineOpacity = e.style && e.style.lineOpacity !== undefined ? e.style.lineOpacity : 1;
  }
  return nf;
}

function remotePhotoURL(f) {
  const props = f && f.properties || {};
  for (const p of [props.photoUrl, props.photo]) {
    if (typeof p === 'string' && /^https?:\/\//i.test(p)) return p;
  }
  return '';
}

let exportPhotoConfirmResolve = null;
function confirmExportWithoutPhotos(photos, format) {
  const text = format === 'kml'
    ? `所选点位含 ${photos} 张本地照片，单个 KML 无法打包本地照片，导出后将移除这些照片、只保留坐标（远程照片 URL 会保留），是否继续？`
    : `所选点位含 ${photos} 张照片，GPX 将移除照片信息只保留坐标，是否继续？`;
  document.getElementById('export-photo-confirm-text').textContent = text;
  document.getElementById('export-photo-confirm-modal').hidden = false;
  return new Promise(resolve => { exportPhotoConfirmResolve = resolve; });
}
function confirmPhotoExport(format, fc) {
  const count = fc.features.filter(f => {
    if (format === 'gpx') return !!photoPathOf(f) || !!remotePhotoURL(f);
    if (format === 'kml') return !!photoPathOf(f) && !remotePhotoURL(f);
    return false;
  }).length;
  return count ? confirmExportWithoutPhotos(count, format) : Promise.resolve(true);
}
function setExportTrackResult(path, format, fc) {
  if (!path) {
    setStatus('导出已取消', 'warn');
    return;
  }
  const remoteCount = format === 'kml' ? fc.features.filter(f => remotePhotoURL(f)).length : 0;
  setStatus('已导出: ' + path + (remoteCount ? `（已保留 ${remoteCount} 个远程照片 URL）` : ''), 'ok');
}
function finishExportPhotoConfirm(ok) {
  const resolve = exportPhotoConfirmResolve;
  exportPhotoConfirmResolve = null;
  document.getElementById('export-photo-confirm-modal').hidden = true;
  if (resolve) resolve(ok);
}
document.getElementById('export-photo-confirm-ok').addEventListener('click', () => finishExportPhotoConfirm(true));
document.getElementById('export-photo-confirm-cancel').addEventListener('click', () => finishExportPhotoConfirm(false));

// 勾选的同组子项合并为一个 FeatureCollection：线段子项只贡献
// LineString/MultiLineString（丢弃内部点位副本，避免与标记点位重复），
// 标记点位子项贡献 Point 等非线 features；v1.19.0 点位范围单选为
// 「仅归属本线段」时，标记点位贡献再按归属过滤（共享/其他线段不导出）
function buildExportFC() {
  const feats = [];
  const openEntry = entries.find(x => x.id === fmtEntryId);
  const scopeOwn = !!openEntry && !openEntry.isMarker &&
    !document.getElementById('fmt-scope').hidden &&
    document.querySelector('#fmt-scope input[value="own"]').checked;
  // 本次勾选导出、且落在文件里的线段名（点位归属只保留这些）
  const exportedNames = new Set();
  for (const cb of document.querySelectorAll('#fmt-children input[type=checkbox]:checked')) {
    const ce = entries.find(x => x.id === Number(cb.dataset.entryId));
    if (ce && !ce.isMarker) exportedNames.add(childDisplayName(ce));
  }
  for (const ce of orderedEntries()) {
    const cb = document.querySelector(`#fmt-children input[data-entry-id="${ce.id}"]`);
    if (!cb || !cb.checked) continue;
    for (const f of ce.fc.features) {
      const t = (f.geometry || {}).type;
      const isLine = t === 'LineString' || t === 'MultiLineString';
      if (!(ce.isMarker ? !isLine : isLine)) continue;
      if (ce.isMarker && scopeOwn && !pointVisibleForLineEntry(f, openEntry)) continue;
      if (ce.isMarker) {
        // 点位归属联动（v0.24.1/v0.24.2）：只保留本次真正导出的线段名，
        // 未勾选/未导出轨迹的引用一律剔除；剔除后为空按共享处理（克隆覆写，不动原始数据）。
        // 纯点位导出（文件内没有任何线段）时也剔除，避免指向不存在的轨迹。
        if (f.properties && Array.isArray(f.properties.tracks) && f.properties.tracks.length) {
          const nf = withKmlExportStyle(f, ce);
          const tracks = [...new Set(nf.properties.tracks.filter(n => exportedNames.has(n)))];
          if (tracks.length) nf.properties.tracks = tracks;
          else delete nf.properties.tracks;
          feats.push(nf);
          continue;
        }
      }
      feats.push(withKmlExportStyle(f, ce));
    }
  }
  return { type: 'FeatureCollection', features: feats };
}

async function exportEntryTrack(format) {
  try {
    const e = entries.find(x => x.id === fmtEntryId);
  const kind = fmtKind;
  const fc = buildExportFC();
  if (!e || !fc.features.length) {
    fmtEntryId = null;
    fmtKind = 'track';
    fmtModal.hidden = true;
    return;
  }
  // KML 保留远程照片 URL，仅本地照片需要确认；GPX 不保留照片信息。
  if (!(await confirmPhotoExport(format, fc))) {
    return; // 保持弹窗，可改选 KMZ
  }
  fmtEntryId = null;
  fmtKind = 'track';
  fmtModal.hidden = true;
  if (!window.go || !window.go.main || !window.go.main.App) {
    setStatus('浏览器调试模式不支持导出（无 Go 绑定）', 'warn');
    return;
  }
  if (format === 'kmz') {
      // KMZ：doc.kml + files/ 照片（Go 端打包，读取失败的照片跳过并在结果中提示）
      const raw = await window.go.main.App.ExportKMZ(e.name, JSON.stringify(fc));
      const r = JSON.parse(raw || '{}');
      if (r.path) {
        const skipN = (r.skipped || []).length;
        setStatus('已导出: ' + r.path + (skipN ? `（${skipN} 张照片读取失败已跳过）` : ''),
          skipN ? 'warn' : 'ok');
      } else {
        setStatus('导出已取消', 'warn');
      }
      return;
    }
    if (kind === 'points' && !fc.features.some(f =>
      ['LineString', 'MultiLineString'].includes((f.geometry || {}).type))) {
      // 只导出点位：过滤 Point/MultiPoint（含地图隐藏点）。
      // 若对话框里同时勾选了线段，则落到下面的合并导出，线段会真正写进文件（v0.24.2）。
      const pfc = {
        type: 'FeatureCollection',
        features: fc.features.filter(f =>
          ['Point', 'MultiPoint'].includes((f.geometry || {}).type)),
      };
      const path = await window.go.main.App.ExportPoints(e.name, JSON.stringify(pfc), format);
      if (path) setStatus('已导出: ' + path, 'ok');
      else setStatus('导出已取消', 'warn');
      return;
    }
    const path = await window.go.main.App.ExportTrack(e.name, JSON.stringify(fc), format);
    setExportTrackResult(path, format, fc);
  } catch (err) {
    setStatus('导出失败: ' + (err.message || err), 'warn');
  }
}
document.getElementById('fmt-kml').addEventListener('click', () => exportEntryTrack('kml'));
document.getElementById('fmt-gpx').addEventListener('click', () => exportEntryTrack('gpx'));
document.getElementById('fmt-kmz').addEventListener('click', () => exportEntryTrack('kmz'));

// ==================== 导出线路（v1.13.0 全局导出对话框） ====================
// 全部 group 的子项按组勾选（默认全选），线段可重命名（留空回退原名），
// 合并为一个文件：线段子项只贡献线 features（丢弃内部点位副本），标记点位子项贡献
// Point 等非线 features；KMZ 仅在勾选内容含带 photo 点位时出现；KML/GPX 含照片时确认。
const exportTracksModal = document.getElementById('export-tracks-modal');

function openExportTracksModal() {
  if (!groups.length) {
    setStatus('没有可导出的线路', 'warn');
    return;
  }
  const box = document.getElementById('export-tracks-list');
  box.innerHTML = '';
  for (const g of groups) {
    const gt = document.createElement('div');
    gt.className = 'exp-group-title';
    gt.textContent = g.name;
    gt.title = g.name;
    box.appendChild(gt);
    for (const e of groupEntries(g)) {
      const row = document.createElement('label');
      row.className = 'exp-row';
      row.dataset.entryId = e.id;
      const cb = document.createElement('input');
      cb.type = 'checkbox';
      cb.checked = true;
      cb.dataset.entryId = e.id;
      cb.addEventListener('change', refreshExportTracksBtn);
      row.appendChild(cb);
      if (e.isMarker) {
        // 标记点位子项不需要重命名输入框
        const nm = document.createElement('span');
        nm.textContent = childDisplayName(e);
        nm.title = e.name;
        row.appendChild(nm);
      } else {
        const input = document.createElement('input');
        input.type = 'text';
        input.className = 'exp-rename';
        input.value = childDisplayName(e);
        input.title = '导出线段名称（留空回退原名）';
        input.dataset.entryId = e.id;
        row.appendChild(input);
      }
      box.appendChild(row);
    }
  }
  refreshExportTracksBtn();
  clampModalSize(document.getElementById('export-tracks-panel'), 480, 300);
  exportTracksModal.hidden = false;
}
document.getElementById('btn-export-tracks').addEventListener('click', openExportTracksModal);
document.getElementById('exp-cancel').addEventListener('click', () => {
  exportTracksModal.hidden = true;
});

// 勾选 + 重命名合并构建导出 FC：返回 {fc, photos}（photos = 带照片点位数）
function buildExportTracksFC() {
  // 第一遍：勾选线段子项的 原名→新名 映射与最终导出名集合（留空回退原名）
  const renameMap = {};
  const exportedNames = new Set();
  for (const e of orderedEntries()) {
    const row = document.querySelector(`#export-tracks-list .exp-row[data-entry-id="${e.id}"]`);
    const cb = row && row.querySelector('input[type=checkbox]');
    if (!cb || !cb.checked) continue;
    const oldName = childDisplayName(e);
    const input = row.querySelector('input.exp-rename');
    const nn = input ? input.value.trim() : '';
    const finalName = nn || oldName;
    exportedNames.add(finalName);
    if (nn && nn !== oldName) renameMap[oldName] = nn;
  }
  const feats = [];
  let photos = 0;
  for (const e of orderedEntries()) {
    const row = document.querySelector(`#export-tracks-list .exp-row[data-entry-id="${e.id}"]`);
    const cb = row && row.querySelector('input[type=checkbox]');
    if (!cb || !cb.checked) continue;
    // 线段重命名（仅线段子项；留空回退原名）
    const renameInput = row.querySelector('input.exp-rename');
    const rename = renameInput ? renameInput.value.trim() : '';
    for (const f of e.fc.features) {
      const t = (f.geometry || {}).type;
      const isLine = t === 'LineString' || t === 'MultiLineString';
      if (e.isMarker ? !isLine : isLine) {
        if (photoPathOf(f)) photos++;
        if (!e.isMarker && rename) {
          // 克隆覆写名称，不动原始 fc
          const nf = withKmlExportStyle(f, e);
          nf.properties = Object.assign({}, nf.properties, { name: rename });
          feats.push(nf);
        } else if (e.isMarker && f.properties && Array.isArray(f.properties.tracks) && f.properties.tracks.length) {
          // 点位归属联动（v1.14.0）：旧名映射为新名；被引用但未勾选导出的轨迹名剔除；
          // 剔除后为空则按共享处理（克隆覆写，不动原始数据）
          const nf = withKmlExportStyle(f, e);
          const tracks = [...new Set(nf.properties.tracks
            .map(n => renameMap[n] || n)
            .filter(n => exportedNames.has(n)))];
          if (tracks.length) nf.properties.tracks = tracks;
          else delete nf.properties.tracks;
          feats.push(nf);
        } else {
          feats.push(withKmlExportStyle(f, e));
        }
      }
    }
  }
  return { fc: { type: 'FeatureCollection', features: feats }, photos };
}

function refreshExportTracksBtn() {
  const any = !!document.querySelector('#export-tracks-list input[type=checkbox]:checked');
  const { photos } = buildExportTracksFC();
  document.getElementById('exp-kmz').hidden = photos === 0;
  for (const id of ['exp-kml', 'exp-gpx', 'exp-kmz']) {
    document.getElementById(id).disabled = !any;
  }
}

async function exportTracksGo(format) {
  try {
    const { fc } = buildExportTracksFC();
    if (!fc.features.length) {
      setStatus('所选内容没有可导出的线段或点位', 'warn');
      return;
    }
    if (!(await confirmPhotoExport(format, fc))) {
      return; // 保持弹窗，可改选 KMZ
    }
    exportTracksModal.hidden = true;
    if (!window.go || !window.go.main || !window.go.main.App) {
      setStatus('浏览器调试模式不支持导出（无 Go 绑定）', 'warn');
      return;
    }
    if (format === 'kmz') {
      const raw = await window.go.main.App.ExportKMZ('导出线路', JSON.stringify(fc));
      const r = JSON.parse(raw || '{}');
      if (r.path) {
        const skipN = (r.skipped || []).length;
        setStatus('已导出: ' + r.path + (skipN ? `（${skipN} 张照片读取失败已跳过）` : ''),
          skipN ? 'warn' : 'ok');
      } else {
        setStatus('导出已取消', 'warn');
      }
      return;
    }
    const path = await window.go.main.App.ExportTrack('导出线路', JSON.stringify(fc), format);
    setExportTrackResult(path, format, fc);
  } catch (err) {
    setStatus('导出失败: ' + (err.message || err), 'warn');
  }
}
document.getElementById('exp-kml').addEventListener('click', () => exportTracksGo('kml'));
document.getElementById('exp-gpx').addEventListener('click', () => exportTracksGo('gpx'));
document.getElementById('exp-kmz').addEventListener('click', () => exportTracksGo('kmz'));

// ==================== 详情面板拖拽调整大小 ====================
const panelSizes = {}; // entryId -> {w, h}

function makePanelResizable(panel, entryId) {
  const handle = document.createElement('div');
  handle.className = 'info-resize';
  handle.title = '拖拽调整大小';
  handle.addEventListener('mousedown', (ev) => {
    ev.preventDefault();
    const startRect = panel.getBoundingClientRect();
    const startX = ev.clientX, startY = ev.clientY;
    const mapRect = document.getElementById('map').getBoundingClientRect();
    const maxW = mapRect.width * 0.8, maxH = mapRect.height * 0.8;
    const onMove = (e2) => {
      // 手柄在左下角：向左拖变宽、向下拖变高
      panel.style.maxHeight = 'none'; // 用户拖高时解除默认 45vh 上限
      const w = Math.min(maxW, Math.max(267, startRect.width + (startX - e2.clientX)));
      const h = Math.min(maxH, Math.max(120, startRect.height + (e2.clientY - startY)));
      panel.style.width = Math.round(w) + 'px';
      panel.style.height = Math.round(h) + 'px';
      panelSizes[entryId] = { w: Math.round(w), h: Math.round(h) };
    };
    const onUp = () => {
      document.removeEventListener('mousemove', onMove);
      document.removeEventListener('mouseup', onUp);
    };
    document.addEventListener('mousemove', onMove);
    document.addEventListener('mouseup', onUp);
  });
  panel.appendChild(handle);
}

// ==================== 轨迹分析 ====================
let analysisState = null; // {entryId, rows}

// 轨迹线在 [d0, d1] 之间的逐段爬升/下降（端点插值 + 中间顶点）
function climbBetween(entry, coords, d0, d1) {
  const seq = [];
  const e0 = pointAtDistanceFull(entry, coords, d0);
  if (e0.ele !== null) seq.push(e0.ele);
  let acc = 0;
  for (let i = 1; i < coords.length; i++) {
    const a = coords[i - 1], b = coords[i];
    const seg = haversineKm(a, b);
    const s0 = acc, s1 = acc + seg;
    if (s0 > d0 && s0 < d1 && getEle(entry, a) !== null) seq.push(getEle(entry, a));
    if (s1 > d0 && s1 < d1 && getEle(entry, b) !== null) seq.push(getEle(entry, b));
    acc = s1;
  }
  const e1 = pointAtDistanceFull(entry, coords, d1);
  if (e1.ele !== null) seq.push(e1.ele);
  let asc = 0, desc = 0;
  for (let i = 1; i < seq.length; i++) {
    const d = seq[i] - seq[i - 1];
    if (d > 0) asc += d; else desc -= d;
  }
  return { asc, desc };
}

// 计算分析行：只含在轨迹上的点位（偏距 ≤200m），按沿线距离排序
function computeAnalysisRows(e) {
  const lines = entryLines(e);
  if (!lines.length) return null;
  const pts = [];
  const pointFeats = e.fc.features.filter(f => (f.geometry || {}).type === 'Point');
  pointFeats.forEach((f, pi) => {
    // 只取详情面板勾选的点位（无勾选状态记录时视为全选——兼容旧数据）
    if (e.analysisSel && !e.analysisSel.has(pi)) return;
    // 归属过滤（v1.14.0）：先按归属（共享或含本线段），再走 50m 距离规则
    if (!pointVisibleForLineEntry(f, e)) return;
    const g = f.geometry || {};
    // 投影到最近的线
    let best = null, bestLine = 0;
    lines.forEach((lc, li) => {
      const p = projectPointToTrack(e, g.coordinates, [lc]);
      if (!best || p.offM < best.offM) { best = p; bestLine = li; }
    });
    if (best.offM > 50) return; // 分析口径：偏距 >50m 不纳入
    pts.push({
      name: (f.properties && f.properties.name) || '（未命名）',
      alongKm: best.alongKm, ele: best.ele, lineIdx: bestLine,
    });
  });
  if (!pts.length) return null;
  pts.sort((a, b) => a.alongKm - b.alongKm);
  const rows = [];
  let prevKm = 0, prevAsc = 0, prevDesc = 0;
  const prof = shouldUseProfile() ? e.profile : null;
  for (const p of pts) {
    const segKm = p.alongKm - prevKm;
    let ele, asc, desc, cumA, cumD;
    if (prof) {
      // 剖面口径：海拔与爬升均取自重采样 DEM 剖面
      const cur = profileAt(prof, p.alongKm);
      ele = Math.round(cur.ele);
      cumA = cur.asc; cumD = cur.desc;
      asc = cur.asc - prevAsc;
      desc = cur.desc - prevDesc;
      prevAsc = cur.asc;
      prevDesc = cur.desc;
    } else {
      // 剖面不可用（DEM 全失败）回退原始投影口径
      ele = p.ele === null ? null : Math.round(p.ele);
      const r = climbBetween(e, lines[p.lineIdx], prevKm, p.alongKm);
      asc = r.asc;
      desc = r.desc;
      cumA = (rows.length ? rows[rows.length - 1].totalAsc : 0) + asc;
      cumD = (rows.length ? rows[rows.length - 1].totalDesc : 0) + desc;
      prevAsc = cumA;
      prevDesc = cumD;
    }
    rows.push({
      name: p.name,
      ele,
      segKm: Math.round(segKm * 10) / 10,
      accKm: Math.round(p.alongKm * 10) / 10,
      segAsc: Math.round(asc),
      segDesc: Math.round(desc),
      totalAsc: Math.round(cumA),
      totalDesc: Math.round(cumD),
    });
    prevKm = p.alongKm;
  }
  // 末点之后的末段：追加「终点」行使末行累计与详情面板（全程）一致
  const totalKm = lines.reduce((s, c) => s + lineLengthKm(c), 0);
  if (totalKm - prevKm > 0.05) {
    const segKm = totalKm - prevKm;
    let ele, asc, desc, cumA, cumD;
    if (prof) {
      const cur = profileAt(prof, totalKm);
      ele = Math.round(cur.ele);
      cumA = cur.asc; cumD = cur.desc;
      asc = cur.asc - prevAsc; desc = cur.desc - prevDesc;
    } else {
      const lastLine = lines[lines.length - 1];
      const lastPt = lastLine[lastLine.length - 1];
      const e0 = getEle(e, lastPt);
      ele = e0 === null ? null : Math.round(e0);
      const r = climbBetween(e, lines[pts[pts.length - 1].lineIdx], prevKm, totalKm);
      asc = r.asc; desc = r.desc;
      cumA = rows[rows.length - 1].totalAsc + asc;
      cumD = rows[rows.length - 1].totalDesc + desc;
    }
    rows.push({
      name: '终点',
      ele,
      segKm: Math.round(segKm * 10) / 10,
      accKm: Math.round(totalKm * 10) / 10,
      segAsc: Math.round(asc),
      segDesc: Math.round(desc),
      totalAsc: Math.round(cumA),
      totalDesc: Math.round(cumD),
    });
  }
  return rows;
}

function openAnalysisModal(entryId) {
  const e = entries.find(x => x.id === entryId);
  if (!e) return;
  const rows = computeAnalysisRows(e);
  clampModalSize(document.getElementById('analysis-panel'), 640, 380);
  if (!rows) {
    // 勾选的点位均不在轨迹上（50m 内无点）
    analysisState = null;
    document.getElementById('analysis-profile-wrap').style.display = 'none';
    document.getElementById('analysis-title').textContent = '轨迹分析：' + e.name;
    document.getElementById('analysis-tbody').innerHTML =
      '<tr><td colspan="8" style="color:#99a;text-align:center;padding:16px">勾选的点位均不在轨迹上，无法分析</td></tr>';
    document.getElementById('analysis-modal').hidden = false;
    return;
  }
  analysisState = { entryId, rows, selIdx: -1 };
  document.getElementById('analysis-profile-wrap').style.display = '';
  document.getElementById('analysis-title').textContent = '轨迹分析：' + e.name;
  const tbody = document.getElementById('analysis-tbody');
  tbody.innerHTML = '';
  rows.forEach((r, ri) => {
    const tr = document.createElement('tr');
    for (const v of [r.name, r.ele === null ? '--' : r.ele, r.segKm, r.accKm, r.segAsc, r.segDesc, r.totalAsc, r.totalDesc]) {
      const td = document.createElement('td');
      td.textContent = v;
      tr.appendChild(td);
    }
    // 行点击：单选高亮 + 剖面对应分段区域高亮（再点取消）
    tr.addEventListener('click', () => selectAnalysisRow(ri));
    tbody.appendChild(tr);
  });
  document.getElementById('analysis-modal').hidden = false;
  drawAnalysisProfile();
}

// 轨迹分析行单选：-1 取消；选中行高亮 + 剖面分段区域高亮
function selectAnalysisRow(idx) {
  if (!analysisState) return;
  analysisState.selIdx = analysisState.selIdx === idx ? -1 : idx;
  document.querySelectorAll('#analysis-tbody tr').forEach((tr, i) => {
    tr.classList.toggle('row-selected', i === analysisState.selIdx);
  });
  drawAnalysisProfile();
}

// 分析弹窗高程剖面：与轨迹分析表完全同口径（原始/DEM 开关共用 entry.profile / 原始折线）
function analysisSeries(e) {
  if (shouldUseProfile() && e.profile && e.profile.distances && e.profile.distances.length > 1) {
    return { km: e.profile.distances, ele: e.profile.eles };
  }
  // 原始口径：与全局爬升图 collectProfiles 相同（过滤无高程点后逐段累计）
  const km = [], ele = [];
  let acc = 0;
  for (const line of entryLines(e)) {
    let prev = null;
    for (const c of line) {
      const el = getEle(e, c);
      if (el === null) { prev = null; continue; }
      if (prev) acc += haversineKm(prev, c);
      km.push(acc);
      ele.push(el);
      prev = c;
    }
  }
  return km.length > 1 ? { km, ele } : null;
}

function drawAnalysisProfile() {
  const wrap = document.getElementById('analysis-profile-wrap');
  const canvas = document.getElementById('analysis-profile-canvas');
  const dpr = window.devicePixelRatio || 1;
  const w = wrap.clientWidth, h = wrap.clientHeight;
  if (w === 0) return;
  canvas.width = w * dpr;
  canvas.height = h * dpr;
  const ctx = canvas.getContext('2d');
  ctx.scale(dpr, dpr);
  ctx.clearRect(0, 0, w, h);
  ctx.font = '10px sans-serif';
  const e = analysisState && entries.find(x => x.id === analysisState.entryId);
  const s = e && analysisSeries(e);
  if (!s) {
    wrap.dataset.kmScale = '';
    ctx.fillStyle = '#99a';
    ctx.textAlign = 'center';
    ctx.fillText('无高程数据', w / 2, h / 2);
    return;
  }
  const rows = analysisState.rows;
  const maxKm = s.km[s.km.length - 1];
  let minEle = Infinity, maxEle = -Infinity;
  for (const v of s.ele) { minEle = Math.min(minEle, v); maxEle = Math.max(maxEle, v); }
  if (maxEle - minEle < 10) { maxEle += 5; minEle -= 5; }
  const elePad = (maxEle - minEle) * 0.08;
  minEle -= elePad; maxEle += elePad;
  const padL = 44, padR = 12, padT = 12, padB = 56;
  const plotW = w - padL - padR, plotH = h - padT - padB;
  const x = km => padL + (km / maxKm) * plotW;
  const y = ele => padT + (1 - (ele - minEle) / (maxEle - minEle)) * plotH;
  // 供点击反查：记录坐标映射
  wrap.dataset.kmScale = JSON.stringify({ padL, plotW, maxKm });

  // 坐标轴与刻度
  ctx.strokeStyle = '#999';
  ctx.fillStyle = '#667';
  ctx.lineWidth = 1;
  ctx.textAlign = 'center';
  ctx.beginPath();
  ctx.moveTo(padL, padT); ctx.lineTo(padL, padT + plotH); ctx.lineTo(padL + plotW, padT + plotH);
  ctx.stroke();
  const xStep = niceStep(maxKm, 6);
  for (let v = 0; v <= maxKm + 1e-9; v += xStep) {
    const px = x(v);
    ctx.beginPath(); ctx.moveTo(px, padT + plotH); ctx.lineTo(px, padT + plotH + 4); ctx.stroke();
    ctx.fillText((Math.round(v * 10) / 10) + '', px, padT + plotH + 14);
  }
  ctx.textAlign = 'right';
  const yStep = niceStep(maxEle - minEle, 4);
  for (let v = Math.ceil(minEle / yStep) * yStep; v <= maxEle; v += yStep) {
    const py = y(v);
    ctx.beginPath(); ctx.moveTo(padL - 4, py); ctx.lineTo(padL, py); ctx.stroke();
    ctx.fillText(Math.round(v) + '', padL - 6, py + 3);
  }
  ctx.textAlign = 'left';
  ctx.fillText('km', padL + plotW - 16, padT + plotH + 14);
  ctx.fillText('m', 6, padT + 8);

  // 选中分段区域：两条点位虚线 + 曲线 + 横轴围成，轨迹色 50% 填充（先铺底再画曲线）
  const sel = analysisState.selIdx;
  if (sel >= 0 && sel < rows.length) {
    const km1 = sel === 0 ? 0 : rows[sel - 1].accKm;
    const km2 = rows[sel].accKm;
    ctx.fillStyle = hexA(e.style.color, 0.5);
    ctx.beginPath();
    ctx.moveTo(x(km1), padT + plotH);
    ctx.lineTo(x(km1), y(seriesEleAt({ distKm: s.km, ele: s.ele }, km1)));
    for (let i = 0; i < s.km.length; i++) {
      if (s.km[i] >= km1 && s.km[i] <= km2) ctx.lineTo(x(s.km[i]), y(s.ele[i]));
    }
    ctx.lineTo(x(km2), y(seriesEleAt({ distKm: s.km, ele: s.ele }, km2)));
    ctx.lineTo(x(km2), padT + plotH);
    ctx.closePath();
    ctx.fill();
  }

  // 剖面曲线（完整连续轨迹）
  ctx.strokeStyle = e.style.color;
  ctx.lineWidth = 1.5;
  ctx.beginPath();
  s.km.forEach((d, i) => {
    const px = x(d), py = y(s.ele[i]);
    if (i === 0) ctx.moveTo(px, py); else ctx.lineTo(px, py);
  });
  ctx.stroke();

  // 点位标注：垂直虚线（横轴→曲线交点）+ 交点海拔（描边文字遮挡曲线）+ 横轴下方 45° 名称（重叠抽稀）
  const labelXs = [];
  rows.forEach((r, ri) => {
    const ele = r.ele !== null ? r.ele : seriesEleAt({ distKm: s.km, ele: s.ele }, r.accKm);
    if (ele === null) return;
    const px = x(r.accKm), py = y(ele);
    const emph = ri === sel;
    ctx.strokeStyle = e.style.color;
    ctx.lineWidth = emph ? 2 : 1;
    ctx.setLineDash([3, 3]);
    ctx.beginPath(); ctx.moveTo(px, padT + plotH); ctx.lineTo(px, py); ctx.stroke();
    ctx.setLineDash([]);
    ctx.fillStyle = e.style.color;
    ctx.beginPath(); ctx.arc(px, py, emph ? 4 : 3, 0, Math.PI * 2); ctx.fill();
    ctx.strokeStyle = '#fff';
    ctx.beginPath(); ctx.arc(px, py, emph ? 4 : 3, 0, Math.PI * 2); ctx.stroke();
    // 海拔数值：圆点旁，白色描边遮挡曲线保证清晰
    const nearRight = px > padL + plotW - 50;
    ctx.textAlign = nearRight ? 'right' : 'left';
    const tx = nearRight ? px - 5 : px + 5;
    const eleY = Math.max(padT + 11, py - 6);
    ctx.lineWidth = 3;
    ctx.strokeStyle = 'rgba(255,255,255,0.9)';
    ctx.strokeText(Math.round(ele) + '', tx, eleY);
    ctx.fillStyle = '#223';
    ctx.fillText(Math.round(ele) + '', tx, eleY);
    ctx.lineWidth = 1;
    // 点位名：横轴下方 45° 旋转，重叠抽稀（不改变点位位置）
    const approxW = r.name.length * 10 * 0.5 + 12;
    if (labelXs.every(v => Math.abs(v - px) > approxW)) {
      labelXs.push(px);
      ctx.save();
      ctx.translate(px, padT + plotH + 18);
      ctx.rotate(-Math.PI / 4);
      ctx.textAlign = 'right';
      ctx.fillStyle = emph ? '#0b4f9e' : '#445';
      ctx.fillText(r.name, 0, 0);
      ctx.restore();
    }
  });
}

// 颜色 hex (#rrggbb) + 透明度 → rgba
function hexA(hex, a) {
  const m = /^#?([0-9a-f]{6})$/i.exec(hex || '');
  if (!m) return `rgba(60,120,200,${a})`;
  const n = parseInt(m[1], 16);
  return `rgba(${(n >> 16) & 255},${(n >> 8) & 255},${n & 255},${a})`;
}

// 剖面点击：按横轴距离定位分段 → 选中并高亮表格对应行（滚动可见；再点已选区域取消）
document.getElementById('analysis-profile-canvas').addEventListener('click', (ev) => {
  if (!analysisState || !analysisState.rows || !analysisState.rows.length) return;
  const wrap = document.getElementById('analysis-profile-wrap');
  if (!wrap.dataset.kmScale) return;
  const { padL, plotW, maxKm } = JSON.parse(wrap.dataset.kmScale);
  const rect = ev.target.getBoundingClientRect();
  const km = (ev.clientX - rect.left - padL) / plotW * maxKm;
  if (km < 0) return;
  const rows = analysisState.rows;
  // 行 i 对应分段 (rows[i-1].accKm, rows[i].accKm]；首行对应起点至首点
  let idx = rows.length - 1;
  for (let i = 0; i < rows.length; i++) {
    if (km <= rows[i].accKm + 1e-9) { idx = i; break; }
  }
  selectAnalysisRow(idx);
  if (analysisState.selIdx >= 0) {
    const tr = document.querySelectorAll('#analysis-tbody tr')[analysisState.selIdx];
    if (tr) tr.scrollIntoView({ block: 'nearest' });
  }
});
new ResizeObserver(() => {
  if (!document.getElementById('analysis-modal').hidden) drawAnalysisProfile();
}).observe(document.getElementById('analysis-profile-wrap'));

document.getElementById('analysis-close').addEventListener('click', () => {
  analysisState = null;
  document.getElementById('analysis-modal').hidden = true;
});

// 复制文本到剪贴板：优先 clipboard API，失败回退隐藏 textarea + execCommand
async function copyTextToClipboard(text) {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch (_) {
    try {
      const ta = document.createElement('textarea');
      ta.value = text;
      ta.style.position = 'fixed';
      ta.style.opacity = '0';
      document.body.appendChild(ta);
      ta.select();
      const ok = document.execCommand('copy');
      document.body.removeChild(ta);
      return ok;
    } catch (_) { return false; }
  }
}

// 「复制数据」：当前分析表格 → TSV（首行表头含单位，末尾附数据来源说明），可直接粘贴进 Excel
document.getElementById('analysis-copy').addEventListener('click', async () => {
  const btn = document.getElementById('analysis-copy');
  if (!analysisState || !analysisState.rows || !analysisState.rows.length) {
    setStatus('暂无可复制的分析数据', 'warn');
    return;
  }
  const header = ['点位', '海拔(m)', '分段距离(公里)', '累计距离(公里)', '分段爬升(米)', '分段下降(米)', '累计爬升(米)', '累计下降(米)'];
  const lines = [header.join('\t')];
  for (const r of analysisState.rows) {
    lines.push([r.name, r.ele === null ? '--' : r.ele, r.segKm, r.accKm, r.segAsc, r.segDesc, r.totalAsc, r.totalDesc].join('\t'));
  }
  // 数据来源说明与 Excel 说明行同文案（Go 端统一生成）
  try {
    if (window.go && window.go.main && window.go.main.App && window.go.main.App.AnalysisDisclaimer) {
      const d = await window.go.main.App.AnalysisDisclaimer();
      if (d) lines.push('', d);
    }
  } catch (_) { /* 说明行可选，失败忽略 */ }
  const ok = await copyTextToClipboard(lines.join('\n'));
  if (ok) {
    btn.textContent = '已复制 ✓';
    setStatus('分析数据已复制到剪贴板（TSV，可直接粘贴到 Excel）', 'ok');
    setTimeout(() => { btn.textContent = '复制数据'; }, 1500);
  } else {
    setStatus('复制失败：剪贴板不可用', 'warn');
  }
});

document.getElementById('analysis-export').addEventListener('click', async () => {
  if (!analysisState) return;
  const e = entries.find(x => x.id === analysisState.entryId);
  if (!e) return;
  if (!window.go || !window.go.main || !window.go.main.App) {
    setStatus('浏览器调试模式不支持导出（无 Go 绑定）', 'warn');
    return;
  }
  try {
    const path = await window.go.main.App.ExportAnalysis(
      e.name.replace(/\.(kml|gpx)$/i, ''), JSON.stringify(analysisState.rows));
    if (path) setStatus('已导出: ' + path, 'ok');
    else setStatus('导出已取消', 'warn');
  } catch (err) {
    setStatus('导出失败: ' + (err.message || err), 'warn');
  }
});

// ==================== 用时分析弹窗（V1 时间计算模型） ====================
let timeState = null; // {entryId, rows:[{name,segKm,segAsc,segDesc,techKm,techLevel}], computed, result}

// 基础等效距离 E 的折算系数（打开弹窗即显示，不等「计算」；公式与 Go 端一致）
function timeFactors() {
  const t = (appConfig && appConfig.time) || {};
  return {
    climbFactor: t.climbFactor !== undefined ? t.climbFactor : 1,
    descentFactor: t.descentFactor !== undefined ? t.descentFactor : 0.30,
  };
}

// 小数分钟 → 展示文本（展示取整）：≥60 分钟 "1h 18m"，否则 "45 分钟"
function fmtDuration(min) {
  const t = Math.round(min);
  if (t >= 60) return Math.floor(t / 60) + 'h ' + String(t % 60).padStart(2, '0') + 'm';
  return t + ' 分钟';
}

function openTimeModal(entryId) {
  const e = entries.find(x => x.id === entryId);
  if (!e) return;
  clampModalSize(document.getElementById('time-panel'), 640, 320);
  document.getElementById('time-title').textContent = '用时分析：' + e.name;
  // 时间输入默认值：开始 07:00，计划用时/总关门留空
  document.getElementById('time-start-h').value = 7;
  document.getElementById('time-start-m').value = 0;
  document.getElementById('time-plan-h').value = '';
  document.getElementById('time-plan-m').value = '';
  document.getElementById('time-cutoff-h').value = '';
  document.getElementById('time-cutoff-m').value = '';
  const base = computeAnalysisRows(e); // 与轨迹分析同口径（勾选过滤、50m、「终点」行）
  if (!base) {
    timeState = null;
    document.getElementById('time-tbody').innerHTML =
      '<tr><td colspan="13" style="color:#99a;text-align:center;padding:16px">勾选的点位均不在轨迹上，无法分析</td></tr>';
    setTimeButtons();
    document.getElementById('time-modal').hidden = false;
    return;
  }
  timeState = {
    entryId,
    rows: base.map(r => ({ name: r.name, segKm: r.segKm, segAsc: r.segAsc, segDesc: r.segDesc, techKm: 0, techLevel: 1 })),
    // 首行若为全零分段（通常为「起点」）：展示/复制/导出剔除，内部计算仍按完整序列
    skipFirst: base.length > 0 && base[0].segKm === 0 && base[0].segAsc === 0 && base[0].segDesc === 0,
    computed: false,
    result: null,
    reqSeq: 0, // 自动重算响应序号，防旧响应覆盖新结果
  };
  renderTimeTable();
  document.getElementById('time-modal').hidden = false;
}

// 展示行列表：[{r（分段数据）, res（计算结果）, realIdx}]，按 skipFirst 剔除起点行
function timeDisplayList() {
  const out = [];
  const start = timeState.skipFirst ? 1 : 0;
  for (let i = start; i < timeState.rows.length; i++) {
    out.push({ r: timeState.rows[i], res: timeState.result && timeState.result[i], realIdx: i });
  }
  return out;
}

// 各可累计列的合计（等效距离用内部 E 值求和，非 E′；计划用时仅计划组启用时累计）
function timeSums() {
  const f = timeFactors();
  const s = { km: 0, equiv: 0, asc: 0, desc: 0, tech: 0, eliteMin: 0, cutMin: 0, planMin: 0, hasPlan: false };
  for (const { r, res } of timeDisplayList()) {
    s.km += r.segKm;
    s.equiv += res ? res.equiv : r.segKm + f.climbFactor * r.segAsc / 100 + f.descentFactor * r.segDesc / 100;
    s.asc += r.segAsc;
    s.desc += r.segDesc;
    s.tech += r.techKm;
    if (res) {
      s.eliteMin += res.eliteMin;
      s.cutMin += res.cutoffMin;
      if (res.planMin !== null && res.planMin !== undefined) {
        s.planMin += res.planMin;
        s.hasPlan = true;
      }
    }
  }
  return s;
}

const round1 = v => Math.round(v * 10) / 10;

// 13 列展示文本行（不含起点行，末尾含合计行）：渲染/复制/导出共用同一数据源
function timeTextRows() {
  const f = timeFactors();
  const rows = [];
  for (const { r, res } of timeDisplayList()) {
    const equiv = res ? res.equiv : r.segKm + f.climbFactor * r.segAsc / 100 + f.descentFactor * r.segDesc / 100;
    rows.push([r.name, String(r.segKm), equiv.toFixed(2), String(r.segAsc), String(r.segDesc), String(r.techKm), 'T' + r.techLevel,
      res ? fmtDuration(res.eliteMin) : '', res ? fmtDuration(res.cutoffMin) : '',
      res && res.planMin != null ? fmtDuration(res.planMin) : '',
      res ? res.eliteClock : '', res ? res.cutoffClock : '', res ? (res.planClock || '') : '']);
  }
  const s = timeSums();
  rows.push(['合计', String(round1(s.km)), s.equiv.toFixed(2), String(Math.round(s.asc)), String(Math.round(s.desc)),
    String(round1(s.tech)), '',
    timeState.computed ? fmtDuration(s.eliteMin) : '', timeState.computed ? fmtDuration(s.cutMin) : '',
    timeState.computed && s.hasPlan ? fmtDuration(s.planMin) : '', '', '', '']);
  return rows;
}

function renderTimeTable() {
  const tbody = document.getElementById('time-tbody');
  tbody.innerHTML = '';
  const f = timeFactors();
  for (const { r, res, realIdx } of timeDisplayList()) {
    const tr = document.createElement('tr');
    // 等效距离 E（未含技术加权），打开即显示
    const equiv = res ? res.equiv : r.segKm + f.climbFactor * r.segAsc / 100 + f.descentFactor * r.segDesc / 100;
    for (const v of [r.name, r.segKm, equiv.toFixed(2), r.segAsc, r.segDesc]) {
      const td = document.createElement('td');
      td.textContent = v;
      tr.appendChild(td);
    }
    // 技术路段（公里）：手动输入，0 ≤ Dₜ ≤ 分段距离
    const tdTech = document.createElement('td');
    const inp = document.createElement('input');
    inp.type = 'number'; inp.min = 0; inp.max = r.segKm; inp.step = 0.1; inp.value = r.techKm;
    inp.addEventListener('change', () => {
      const v = parseFloat(inp.value);
      if (!(v >= 0 && v <= r.segKm)) {
        inp.classList.add('invalid');
        setStatus(`「${r.name}」技术路段距离须为 0–${r.segKm} 公里`, 'warn');
        return;
      }
      inp.classList.remove('invalid');
      timeState.rows[realIdx].techKm = v;
      onTimeInputChanged();
    });
    tdTech.appendChild(inp);
    tr.appendChild(tdTech);
    // 技术难度 T1–T4
    const tdLv = document.createElement('td');
    const sel = document.createElement('select');
    for (let lv = 1; lv <= 4; lv++) {
      const opt = document.createElement('option');
      opt.value = lv; opt.textContent = 'T' + lv;
      sel.appendChild(opt);
    }
    sel.value = r.techLevel;
    sel.addEventListener('change', () => { timeState.rows[realIdx].techLevel = +sel.value; onTimeInputChanged(); });
    tdLv.appendChild(sel);
    tr.appendChild(tdLv);
    // 结果 6 列（精英用时/最长用时/计划用时/精英通过/最晚通过/计划通过）：
    // 未计算时为空；计划组未启用时计划两列留空
    const vals = res
      ? [fmtDuration(res.eliteMin), fmtDuration(res.cutoffMin),
        res.planMin != null ? fmtDuration(res.planMin) : '',
        res.eliteClock, res.cutoffClock, res.planClock || '']
      : ['', '', '', '', '', ''];
    for (const v of vals) {
      const td = document.createElement('td');
      td.textContent = v;
      tr.appendChild(td);
    }
    tbody.appendChild(tr);
  }
  // 合计行：可累计列求和（精英/最长/计划用时计算前留空），不可累计列留空
  const s = timeSums();
  const trSum = document.createElement('tr');
  trSum.className = 'sum-row';
  const sumVals = ['合计', round1(s.km), s.equiv.toFixed(2), Math.round(s.asc), Math.round(s.desc), round1(s.tech), '',
    timeState.computed ? fmtDuration(s.eliteMin) : '', timeState.computed ? fmtDuration(s.cutMin) : '',
    timeState.computed && s.hasPlan ? fmtDuration(s.planMin) : '', '', '', ''];
  for (const v of sumVals) {
    const td = document.createElement('td');
    td.textContent = v;
    trSum.appendChild(td);
  }
  tbody.appendChild(trSum);
  setTimeButtons();
}

// 首次计算后，任何输入修改（技术路段/难度/三个时间）立即自动重新计算；
// 尚未首次计算前不生成结果（复制/导出保持置灰）
function onTimeInputChanged() {
  if (!timeState || !timeState.computed) return;
  computeTimeNow();
}

function setTimeButtons() {
  const ok = !!(timeState && timeState.computed);
  document.getElementById('time-copy').disabled = !ok;
  document.getElementById('time-gantt').disabled = !ok;
  document.getElementById('time-export').disabled = !ok;
}

// 用时分析弹窗：右下角手柄拖拽调整宽高（表格区域随之伸缩，列宽自适应）
// 弹窗右下角手柄拖拽调整宽高（用时/轨迹分析/编辑点位弹窗共用），min/max 钳制在视口内
function makeModalResizable(panel, handle, minW, minH) {
  handle.addEventListener('mousedown', (ev) => {
    ev.preventDefault();
    const r0 = panel.getBoundingClientRect();
    const x0 = ev.clientX, y0 = ev.clientY;
    const maxW = window.innerWidth * 0.95, maxH = window.innerHeight * 0.9;
    const onMove = (e2) => {
      panel.style.maxWidth = 'none'; // 解除 panel-wide 的 92vw 上限
      panel.style.maxHeight = 'none';
      const w = Math.min(maxW, Math.max(minW, r0.width + (e2.clientX - x0)));
      const h = Math.min(maxH, Math.max(minH, r0.height + (e2.clientY - y0)));
      panel.style.width = Math.round(w) + 'px';
      panel.style.height = Math.round(h) + 'px';
    };
    const onUp = () => {
      document.removeEventListener('mousemove', onMove);
      document.removeEventListener('mouseup', onUp);
    };
    document.addEventListener('mousemove', onMove);
    document.addEventListener('mouseup', onUp);
  });
}

// 弹窗打开时钳制上次遗留的 inline 尺寸（换视口/异常值不破坏布局）
function clampModalSize(panel, minW, minH) {
  if (!panel.style.width && !panel.style.height) return;
  const maxW = window.innerWidth * 0.95, maxH = window.innerHeight * 0.9;
  const w = Math.min(maxW, Math.max(minW, parseFloat(panel.style.width) || 0));
  const h = Math.min(maxH, Math.max(minH, parseFloat(panel.style.height) || 0));
  panel.style.width = Math.round(w) + 'px';
  panel.style.height = Math.round(h) + 'px';
}

(function initModalResize() {
  makeModalResizable(document.getElementById('time-panel'), document.getElementById('time-resize'), 640, 320);
  makeModalResizable(document.getElementById('analysis-panel'), document.getElementById('analysis-resize'), 640, 380);
  makeModalResizable(document.getElementById('edit-panel'), document.getElementById('edit-resize'), 640, 320);
  makeModalResizable(document.getElementById('export-tracks-panel'), document.getElementById('export-tracks-resize'), 480, 300);
})();

document.getElementById('time-close').addEventListener('click', () => {
  timeState = null;
  document.getElementById('time-modal').hidden = true;
});

// 时间输入变化同样触发自动重算（未首次计算时无效果）
for (const id of ['time-start-h', 'time-start-m', 'time-plan-h', 'time-plan-m', 'time-cutoff-h', 'time-cutoff-m']) {
  document.getElementById(id).addEventListener('change', onTimeInputChanged);
}

// 计算：手动点击与自动重算共用。沿用既有校验（失败仅提示、保留旧结果）；
// seq 防止快速连续输入时旧响应覆盖新结果
async function computeTimeNow() {
  if (!timeState) {
    setStatus('暂无可计算的数据', 'warn');
    return false;
  }
  if (!window.go || !window.go.main || !window.go.main.App) {
    setStatus('浏览器调试模式不支持计算（无 Go 绑定）', 'warn');
    return false;
  }
  const sh = +document.getElementById('time-start-h').value || 0;
  const sm = +document.getElementById('time-start-m').value || 0;
  const ph = document.getElementById('time-plan-h').value;
  const pm = document.getElementById('time-plan-m').value;
  const ch = +document.getElementById('time-cutoff-h').value || 0;
  const cm = +document.getElementById('time-cutoff-m').value || 0;
  const cutoffMin = ch * 60 + cm;
  if (cutoffMin <= 0) {
    setStatus('请填写比赛总关门时长', 'warn');
    return false;
  }
  const planMin = (ph === '' && pm === '') ? null : (+ph || 0) * 60 + (+pm || 0);
  const seq = ++timeState.reqSeq;
  try {
    const raw = await window.go.main.App.ComputeTimeAnalysis(JSON.stringify({
      startMin: sh * 60 + sm, planMin, cutoffMin, rows: timeState.rows,
    }));
    if (!timeState || timeState.reqSeq !== seq) return false; // 期间又有新输入或已关闭，丢弃过期响应
    timeState.result = JSON.parse(raw);
    timeState.inputs = { startMin: sh * 60 + sm, cutoffMin, planMin };
    timeState.computed = true;
    renderTimeTable();
    setStatus('用时分析计算完成', 'ok');
    return true;
  } catch (err) {
    setStatus('计算失败: ' + (err.message || err), 'warn');
    return false;
  }
}

document.getElementById('time-calc').addEventListener('click', () => { computeTimeNow(); });

// 复制内容：13 列 TSV + 数据来源说明（与分析弹窗同风格；不含起点行，含合计行）
document.getElementById('time-copy').addEventListener('click', async () => {
  const btn = document.getElementById('time-copy');
  if (!timeState || !timeState.computed) return;
  const header = ['点位', '分段距离(公里)', '等效距离(公里)', '分段爬升(米)', '分段下降(米)', '技术路段(公里)', '技术难度', '精英用时', '最长用时', '计划用时', '精英通过', '最晚通过', '计划通过'];
  const lines = [header.join('\t')];
  for (const row of timeTextRows()) lines.push(row.join('\t'));
  try {
    if (window.go && window.go.main && window.go.main.App && window.go.main.App.AnalysisDisclaimer) {
      const d = await window.go.main.App.AnalysisDisclaimer();
      if (d) lines.push('', d);
    }
  } catch (_) { /* 说明行可选，失败忽略 */ }
  const ok = await copyTextToClipboard(lines.join('\n'));
  if (ok) {
    btn.textContent = '已复制 ✓';
    setStatus('用时分析已复制到剪贴板（TSV，可直接粘贴到 Excel）', 'ok');
    setTimeout(() => { btn.textContent = '复制内容'; }, 1500);
  } else {
    setStatus('复制失败：剪贴板不可用', 'warn');
  }
});

document.getElementById('time-export').addEventListener('click', async () => {
  if (!timeState || !timeState.computed) return;
  const e = entries.find(x => x.id === timeState.entryId);
  if (!e) return;
  if (!window.go || !window.go.main || !window.go.main.App) {
    setStatus('浏览器调试模式不支持导出（无 Go 绑定）', 'warn');
    return;
  }
  const rows = timeTextRows();
  try {
    const path = await window.go.main.App.ExportTimeAnalysis(
      e.name.replace(/\.(kml|gpx)$/i, ''), JSON.stringify(rows));
    if (path) setStatus('已导出: ' + path, 'ok');
    else setStatus('导出已取消', 'warn');
  } catch (err) {
    setStatus('导出失败: ' + (err.message || err), 'warn');
  }
});

document.getElementById('time-gantt').addEventListener('click', async () => {
  if (!timeState || !timeState.computed) return;
  const state = timeState;
  const e = entries.find(x => x.id === state.entryId);
  if (!e) return;
  if (!window.go || !window.go.main || !window.go.main.App || !window.go.main.App.ExportTimeGantt) {
    setStatus('浏览器调试模式不支持生成甘特图（无 Go 绑定）', 'warn');
    return;
  }
  const btn = document.getElementById('time-gantt');
  btn.disabled = true;
  btn.textContent = '生成中…';
  try {
    const data = timeGanttData(state, e.name);
    const chart = buildTimeGanttSVG(data);
    const html = buildTimeGanttHTML(chart.svg);
    const pngDataURL = await timeGanttPNGDataURL(chart.svg, chart.width, chart.height);
    const raw = await window.go.main.App.ExportTimeGantt(TIME_GANTT_TITLE, html, pngDataURL);
    if (!raw) {
      setStatus('生成甘特图已取消', 'warn');
      return;
    }
    const paths = JSON.parse(raw);
    setStatus(`已生成甘特图：${paths.htmlPath}；截图：${paths.pngPath}`, 'ok');
  } catch (err) {
    setStatus('生成甘特图失败: ' + (err.message || err), 'warn');
  } finally {
    btn.textContent = '生成甘特图';
    setTimeButtons();
  }
});

// ==================== 本地 DEM 高程（A 方案：全局替换） ====================
let useDemEle = false;
let applyScope = 'dem'; // never/dem/original/always

// 重采样+滤波管线是否启用（高程数据源由「本地高程」开关决定）
function shouldUseProfile() {
  if (applyScope === 'always') return true;
  if (applyScope === 'dem') return useDemEle;
  if (applyScope === 'original') return !useDemEle;
  return false; // never
}

function coordKey(c) { return c[0].toFixed(6) + ',' + c[1].toFixed(6); }

// 统一高程取值：开关开且有 DEM 缓存值 → DEM；否则原始第三元素；都没有 → null
function getEle(entry, c) {
  if (useDemEle && entry && entry.demEle) {
    const v = entry.demEle[coordKey(c)];
    if (v !== undefined && v !== null) return v;
  }
  return (c && c.length >= 3) ? c[2] : null;
}

// 批量采样一个条目的全部坐标（轨迹顶点 + 点位 + 面），结果缓存到 entry.demEle
async function sampleEntryElevations(e) {
  if (e.demEle) return 0; // 已缓存
  const seen = new Map(); // key -> [lon, lat]
  for (const f of e.fc.features) {
    const g = f.geometry || {};
    const walk = (coords, depth) => {
      if (depth === 0) seen.set(coordKey(coords), coords);
      else for (const c of coords) walk(c, depth - 1);
    };
    if (g.type === 'Point') walk(g.coordinates, 0);
    else if (g.type === 'MultiPoint' || g.type === 'LineString') walk(g.coordinates, 1);
    else if (g.type === 'MultiLineString' || g.type === 'Polygon') walk(g.coordinates, 2);
    else if (g.type === 'MultiPolygon') walk(g.coordinates, 3);
  }
  const coords = Array.from(seen.values());
  if (!coords.length) return 0;
  const raw = await window.go.main.App.SampleElevations(JSON.stringify(coords));
  const res = JSON.parse(raw);
  e.demEle = {};
  coords.forEach((c, i) => {
    if (res.elev[i] !== null && res.elev[i] !== undefined) {
      e.demEle[coordKey(c)] = Math.round(res.elev[i] * 10) / 10;
    }
  });
  return res.missed;
}

async function sampleAllEntries() {
  let missed = 0;
  for (const e of entries) {
    missed += await sampleEntryElevations(e);
  }
  return missed;
}

function refreshEleViews() {
  refreshData(map);
  renderSidebar();
  renderInfoPanels();
  refreshStatus();
  refreshProfile();
}

document.getElementById('use-dem-ele').addEventListener('change', async (ev) => {
  useDemEle = ev.target.checked;
  // 剖面缓存按开关/场景联动：清空全部条目 profile 并按场景重算
  for (const e of entries) { e.profile = null; e.profileFailed = false; e.profileLoading = false; }
  if (!useDemEle) {
    entries.forEach(e => ensureProfile(e));
    refreshEleViews();
    return;
  }
  if (!window.go || !window.go.main || !window.go.main.App) {
    setStatus('浏览器调试模式不支持 DEM 采样（无 Go 绑定）', 'warn');
    ev.target.checked = false;
    useDemEle = false;
    return;
  }
  setStatus('正在采样高程…', 'ok');
  entries.forEach(e => ensureProfile(e));
  try {
    const missed = await sampleAllEntries();
    refreshEleViews();
    if (missed > 0) {
      setStatus(`${missed} 个点超出 DEM 覆盖范围，已用原始高程`, 'warn');
    }
  } catch (e) {
    setStatus('高程采样失败: ' + (e.message || e), 'warn');
  }
});

// 透明度应用（CSS 变量）
function applyOpacities() {
  const root = document.documentElement;
  if (appConfig && appConfig.ui) {
    root.style.setProperty('--profile-opacity', appConfig.ui.profileOpacity || 0.75);
    root.style.setProperty('--panel-opacity', appConfig.ui.panelOpacity || 0.7);
  }
}

// ==================== 设置弹窗与视图记忆 ====================
let appConfig = null; // GetConfig().config（完整配置快照）
let appVersion = ''; // GetConfig().version（导出图例标题用）
let appConfigPath = ''; // GetConfig().configPath（配置文件绝对路径）
let appSessionPath = ''; // GetConfig().sessionPath（会话缓存绝对路径）

// 地图视图记忆：moveend 防抖 2s 上报
// 地图视图记忆：仅在用户真实操作（拖拽/滚轮）后才上报保存，
// 避免启动时的自动 fitBounds 覆盖记忆视图
let viewArmed = false;
const armViewSave = () => { viewArmed = true; };
map.getCanvas().addEventListener('pointerdown', armViewSave, { once: true });
map.getCanvas().addEventListener('wheel', armViewSave, { once: true, passive: true });

let saveViewTimer = null;
map.on('moveend', () => {
  if (!viewArmed) return;
  clearTimeout(saveViewTimer);
  saveViewTimer = setTimeout(() => {
    if (!window.go || !window.go.main || !window.go.main.App) return;
    const c = map.getCenter();
    window.go.main.App.SaveView(c.lng, c.lat, map.getZoom()).catch(() => {});
  }, 2000);
});

const settingsModal = document.getElementById('settings-modal');

// ---------- 设置：点位属性(type) 勾选网格（v0.25.0） ----------
let ptypeSelection = null; // 设置弹窗内的勾选暂存（Set），点「保存」才写回配置

function renderPtypeGrid() {
  const box = document.getElementById('set-ptype-grid');
  if (!box || !ptypeSelection) return;
  box.innerHTML = '';
  for (const p of POINT_TYPES) {
    const label = document.createElement('label');
    label.className = 'pty-item';
    label.title = `${p.zh} / ${p.en}（${p.t}）`;
    const cb = document.createElement('input');
    cb.type = 'checkbox';
    cb.checked = ptypeSelection.has(p.t);
    cb.addEventListener('change', () => {
      if (cb.checked) ptypeSelection.add(p.t);
      else ptypeSelection.delete(p.t);
      updatePtypeCount();
    });
    label.appendChild(cb);
    // 着色（与地图渲染一致：彩色水滴 + 纯白字形）：剪影 mask 取水滴形状 + 分组固定底色，
    // 字形遮罩 mask 叠纯白色，重新着色无需另存图片
    const ico = document.createElement('span');
    ico.className = 'pty-ico';
    ico.style.setProperty('--m', `url("icons/sil/${p.t}.png")`);
    ico.style.backgroundColor = pointTypeColor(p.t);
    ico.title = `${p.zh} / ${p.en}`;
    const glyph = document.createElement('span');
    glyph.className = 'pty-ico-glyph';
    glyph.style.setProperty('--m', `url("icons/glyph/${p.t}.png")`);
    ico.appendChild(glyph);
    label.appendChild(ico);
    const span = document.createElement('span');
    span.textContent = `${p.zh} ${p.en}`;
    label.appendChild(span);
    box.appendChild(label);
  }
  // 说明文字里的默认图标：形状取 default.png 剪影（无字形，单层即可），颜色沿用 CP 点的分组色
  const dico = document.getElementById('set-default-ico');
  if (dico) {
    dico.style.setProperty('--m', 'url("icons/sil/default.png")');
    dico.style.backgroundColor = pointTypeColor('checkpoint');
  }
  updatePtypeCount();
}

function updatePtypeCount() {
  const cnt = document.getElementById('set-ptype-count');
  if (cnt) cnt.textContent = ptypeSelection ? String(ptypeSelection.size) : '0';
}

function fillSettingsModal() {
  const c = appConfig;
  if (!c) return;
  document.getElementById('set-proxy-enabled').checked = c.proxy.enabled;
  document.getElementById('set-proxy-url').value = c.proxy.url;
  document.getElementById('set-src-osm').checked = c.online.osm.enabled;
  document.getElementById('set-src-otm').checked = c.online.openTopoMap.enabled;
  document.getElementById('set-src-esri').checked = c.online.esriImagery.enabled;
  document.getElementById('set-src-ofm').checked = c.online.openFreeMap.enabled;
  document.getElementById('set-map-dir').value = c.dataDir || '';
  const cfgPathEl = document.getElementById('set-config-path');
  if (cfgPathEl) cfgPathEl.textContent = appConfigPath || '（未知）';
  const sessPathEl = document.getElementById('set-session-path');
  if (sessPathEl) sessPathEl.textContent = appSessionPath || '（未知）';
  document.getElementById('set-export-zoom').value = c.export.defaultZoom;
  document.getElementById('set-export-pad').value = c.export.padKm;
  setSelectValue(document.getElementById('set-point-labels'), c.ui.pointLabels || 'auto');
  // 照片缩略图开关（缺省=开启，兼容旧配置无此键）
  document.getElementById('set-photo-thumbs').checked = c.ui.photoThumbs !== false;
  document.getElementById('set-check-updates').checked = c.ui.checkUpdates !== false;
  document.getElementById('set-overlap-direction').value = c.ui.overlapDirection || 'alternate';
  document.getElementById('set-overlap-px').value = c.ui.overlapPx || 4;
  document.getElementById('set-cache-mb').value = c.cache.onlineTilesMB;
  document.getElementById('set-fav-dir').value = c.favoritesDir || '';
  // 点位属性(type)：勾选集来自配置（缺失=默认 10 个）
  ptypeSelection = new Set(enabledPointTypes());
  renderPtypeGrid();
  // 地图是否用类型图标显示点位（缺省=关闭）
  document.getElementById('set-icon-style').checked = !!(c.points && c.points.iconStyle);
  // 图标大小/透明度（缺省=1）
  document.getElementById('set-icon-size').value = (c.points && c.points.iconSize) || 1;
  document.getElementById('set-icon-opacity').value = (c.points && c.points.iconOpacity) || 1;
  document.getElementById('set-profile-opacity').value = c.ui.profileOpacity || 0.75;
  document.getElementById('set-panel-opacity').value = c.ui.panelOpacity || 0.7;
  if (c.analysis) {
    document.getElementById('set-resample').value = c.analysis.resampleM;
    document.getElementById('set-interp').value = c.analysis.interp;
    document.getElementById('set-min-climb').value = c.analysis.minClimbM;
    document.getElementById('set-min-descent').value = c.analysis.minDescentM;
    document.getElementById('set-hysteresis').value = c.analysis.hysteresisM;
    document.getElementById('set-apply-scope').value = c.analysis.applyScope || 'dem';
  }
  // 时间计算参数（旧配置无 time 节时用默认值）
  const t = c.time || {};
  const td = (id, v, dflt) => { document.getElementById(id).value = v !== undefined ? v : dflt; };
  td('set-t-climb', t.climbFactor, 1);
  td('set-t-descent', t.descentFactor, 0.30);
  td('set-t1', t.t1, 1.00);
  td('set-t2', t.t2, 1.10);
  td('set-t3', t.t3, 1.30);
  td('set-t4', t.t4, 1.50);
  td('set-t-elite-fatigue', t.eliteFatigue, 0.20);
  td('set-t-cutoff-fatigue', t.cutoffFatigue, 0.50);
  td('set-t-mass-fatigue', t.massFatigue, 0.40);
  td('set-t-elite-pace', t.elitePace, 4.0);
  // 默认底图下拉：当前全部候选（含被隐藏的源也可选）
  const sel = document.getElementById('set-default-map');
  sel.innerHTML = '<option value="">（列表第一个）</option>';
  const all = (mapsList.length ? mapsList : []).map(m => m.id);
  for (const m of mapsList) {
    const opt = document.createElement('option');
    opt.value = m.id;
    opt.textContent = m.name || m.id;
    sel.appendChild(opt);
  }
  sel.value = c.defaultMap || '';
}

document.getElementById('btn-settings').addEventListener('click', () => {
  if (!appConfig) {
    setStatus('浏览器调试模式无配置（无 Go 绑定）', 'warn');
    return;
  }
  fillSettingsModal();
  settingsModal.hidden = false;
});
// 本地 mbtiles 地图目录选择（原生目录对话框；取消不改动）
document.getElementById('set-map-dir-pick').addEventListener('click', async () => {
  if (!window.go || !window.go.main || !window.go.main.App || !window.go.main.App.PickMapDir) {
    setStatus('浏览器调试模式不支持目录选择（无 Go 绑定）', 'warn');
    return;
  }
  try {
    const dir = await window.go.main.App.PickMapDir();
    if (dir) document.getElementById('set-map-dir').value = dir;
  } catch (e) {
    setStatus('选择地图目录失败: ' + (e.message || e), 'warn');
  }
});
// 清空地图目录 → 恢复自动探测
document.getElementById('set-map-dir-auto').addEventListener('click', () => {
  document.getElementById('set-map-dir').value = '';
});
// 收藏目录选择（原生目录对话框；取消不改动）
document.getElementById('set-fav-pick').addEventListener('click', async () => {
  if (!window.go || !window.go.main || !window.go.main.App || !window.go.main.App.PickFavoritesDir) {
    setStatus('浏览器调试模式不支持目录选择（无 Go 绑定）', 'warn');
    return;
  }
  try {
    const dir = await window.go.main.App.PickFavoritesDir();
    if (dir) document.getElementById('set-fav-dir').value = dir;
  } catch (e) {
    setStatus('选择目录失败: ' + (e.message || e), 'warn');
  }
});
// 点位类型恢复默认勾选（不立即保存，点「保存」才落盘）
document.getElementById('set-ptype-default').addEventListener('click', () => {
  ptypeSelection = new Set(DEFAULT_POINT_TYPES);
  renderPtypeGrid();
});
document.getElementById('set-cancel').addEventListener('click', () => {
  settingsModal.hidden = true;
});
document.getElementById('set-save').addEventListener('click', async () => {
  const c = JSON.parse(JSON.stringify(appConfig));
  c.proxy.enabled = document.getElementById('set-proxy-enabled').checked;
  c.proxy.url = document.getElementById('set-proxy-url').value.trim();
  c.online.osm.enabled = document.getElementById('set-src-osm').checked;
  c.online.openTopoMap.enabled = document.getElementById('set-src-otm').checked;
  c.online.esriImagery.enabled = document.getElementById('set-src-esri').checked;
  c.online.openFreeMap.enabled = document.getElementById('set-src-ofm').checked;
  // 本地 mbtiles 地图目录（空=自动探测；Go 端校验目录并热重扫）
  const newMapDir = document.getElementById('set-map-dir').value.trim();
  const mapDirChanged = newMapDir !== (c.dataDir || '');
  c.dataDir = newMapDir;
  c.defaultMap = document.getElementById('set-default-map').value;
  c.export.defaultZoom = parseInt(document.getElementById('set-export-zoom').value, 10) || 13;
  c.export.padKm = parseFloat(document.getElementById('set-export-pad').value) || 0;
  c.ui.pointLabels = document.getElementById('set-point-labels').value || 'auto';
  c.ui.photoThumbs = document.getElementById('set-photo-thumbs').checked; // 照片缩略图开关
  c.ui.checkUpdates = document.getElementById('set-check-updates').checked;
  const photoThumbsChanged = photoThumbsEnabled !== c.ui.photoThumbs;
  // 重叠偏移方向/距离（校验 3–10px；保存立即重绘）
  const oDir = document.getElementById('set-overlap-direction').value;
  const oPx = parseFloat(document.getElementById('set-overlap-px').value);
  if (!(oPx >= 3 && oPx <= 10)) {
    setStatus('重叠偏移距离须在 3–10 px 之间', 'warn');
    return;
  }
  c.ui.overlapDirection = oDir;
  c.ui.overlapPx = oPx;
  const overlapChanged = oDir !== overlapDirection || oPx !== overlapPx;
  c.cache.onlineTilesMB = parseInt(document.getElementById('set-cache-mb').value, 10) || 64;
  const favDirChanged = (document.getElementById('set-fav-dir').value.trim() || '') !== (c.favoritesDir || '');
  c.favoritesDir = document.getElementById('set-fav-dir').value.trim();
  // 爬升统计参数（校验）
  const resample = parseFloat(document.getElementById('set-resample').value);
  const minC = parseFloat(document.getElementById('set-min-climb').value);
  const minD = parseFloat(document.getElementById('set-min-descent').value);
  const hyst = parseFloat(document.getElementById('set-hysteresis').value);
  if (!(resample >= 1 && resample <= 500) || !(minC > 0 && minC <= 100) ||
      !(minD > 0 && minD <= 100) || !(hyst >= 1 && hyst <= 100)) {
    setStatus('爬升统计参数非法：重采样 1–500 米，阈值均需为正数', 'warn');
    return;
  }
  const po = parseFloat(document.getElementById('set-profile-opacity').value);
  const pa = parseFloat(document.getElementById('set-panel-opacity').value);
  if (!(po >= 0.1 && po <= 1) || !(pa >= 0.1 && pa <= 1)) {
    setStatus('透明度须在 0.1–1.0 之间', 'warn');
    return;
  }
  c.ui.profileOpacity = po;
  c.ui.panelOpacity = pa;
  const analysisChanged = !c.analysis || c.analysis.resampleM !== resample ||
    c.analysis.interp !== document.getElementById('set-interp').value ||
    c.analysis.minClimbM !== minC || c.analysis.minDescentM !== minD || c.analysis.hysteresisM !== hyst;
  const scope = document.getElementById('set-apply-scope').value;
  const scopeChanged = scope !== applyScope;
  // 时间计算参数（校验：均为非负数，技术系数 ≥1，配速 >0）
  const tp = id => parseFloat(document.getElementById(id).value);
  const tClimb = tp('set-t-climb'), tDesc = tp('set-t-descent');
  const t1 = tp('set-t1'), t2 = tp('set-t2'), t3 = tp('set-t3'), t4 = tp('set-t4');
  const tEF = tp('set-t-elite-fatigue'), tCF = tp('set-t-cutoff-fatigue'), tMF = tp('set-t-mass-fatigue'), tEP = tp('set-t-elite-pace');
  if (!(tClimb >= 0) || !(tDesc >= 0) || !(t1 >= 1) || !(t2 >= 1) || !(t3 >= 1) || !(t4 >= 1) ||
      !(tEF >= 0) || !(tCF >= 0) || !(tMF >= 0) || !(tEP > 0)) {
    setStatus('时间计算参数非法：折算/疲劳参数需为非负数，技术系数 ≥1，精英配速 > 0', 'warn');
    return;
  }
  c.time = {
    climbFactor: tClimb, descentFactor: tDesc,
    t1, t2, t3, t4,
    eliteFatigue: tEF, cutoffFatigue: tCF, massFatigue: tMF, elitePace: tEP,
  };
  c.analysis = {
    resampleM: resample, interp: document.getElementById('set-interp').value,
    minClimbM: minC, minDescentM: minD, hysteresisM: hyst, applyScope: scope,
  };
  // 点位属性(type)：按清单顺序写回（空数组=一个都不启用，与「缺失」区分）
  const iconStyleNext = document.getElementById('set-icon-style').checked;
  const iconStyleChanged = iconStyleNext !== pointIconStyleEnabled;
  const iconSizeNext = clampNum(document.getElementById('set-icon-size').value, 0.5, 2, 1);
  const iconOpacityNext = clampNum(document.getElementById('set-icon-opacity').value, 0.1, 1, 1);
  c.points = {
    enabledTypes: POINT_TYPES.filter(p => ptypeSelection && ptypeSelection.has(p.t))
      .map(p => p.t),
    iconStyle: iconStyleNext,
    iconSize: iconSizeNext,
    iconOpacity: iconOpacityNext,
  };
  if (scopeChanged) applyScope = scope;
  try {
    await window.go.main.App.SaveConfig(JSON.stringify(c));
    appConfig = c;
    settingsModal.hidden = true;
    setStatus(mapDirChanged
      ? '设置已保存（地图目录已重扫，代理/缓存/在线源即时生效，默认底图下次启动生效）'
      : '设置已保存（代理/缓存/在线源即时生效，默认底图下次启动生效）', 'ok');
    applyOpacities(); // 透明度即时生效
    // 照片缩略图开关：即时重渲染点位图层
    if (photoThumbsChanged) {
      photoThumbsEnabled = c.ui.photoThumbs;
      refreshData(map);
    }
    // 点位类型图标开关：即时切换（关闭时退回彩色圆点）
    if (iconStyleChanged) {
      pointIconStyleEnabled = iconStyleNext;
      refreshData(map);
    }
    // 图标大小/透明度：保存立即生效（主地图与导出离屏地图）
    if (iconSizeNext !== ptypeIconSize || iconOpacityNext !== ptypeIconOpacity) {
      ptypeIconSize = iconSizeNext;
      ptypeIconOpacity = iconOpacityNext;
      for (const mm of ptypeMaps()) applyPtypeIconStyle(mm);
    }
    // 重叠偏移参数变更：立即重算重绘
    if (overlapChanged) {
      overlapDirection = oDir;
      overlapPx = oPx;
      overlapParamsChanged();
    }
    // 分析参数或生效场景变更：清全部剖面缓存并重算
    if (analysisChanged || scopeChanged) {
      for (const e of entries) { e.profile = null; e.profileFailed = false; }
      entries.forEach(e => ensureProfile(e));
      refreshEleViews();
    }
    // 在线源开关/地图目录变更即时生效：重新拉取地图列表
    await refreshMapList();
    if (c.ui.checkUpdates) checkForUpdates(true);
    else setUpdateButtonState(null);
    if (mapDirChanged && !mapsList.some(m => m.group === 'local')) {
      setStatus('地图目录已切换，但该目录下未发现可用的矢量 mbtiles 底图', 'warn');
    }
    // 收藏目录变更：立即刷新收藏树并按新目录重新判定收藏状态（不迁移旧文件）
    if (favDirChanged) {
      await refreshFavTree();
      rejudgeFavorites();
    }
  } catch (e) {
    setStatus('保存设置失败: ' + (e.message || e), 'warn');
  }
});

// 重新扫描地图列表（设置保存后调用）
async function refreshMapList() {
  let scanned = [];
  try {
    const p = wailsCall('ListMaps');
    if (p) scanned = JSON.parse(await p) || [];
  } catch (e) { return; }
  const kept = [];
  let removedNames = [];
  for (const m of scanned) {
    try {
      await fetchStyle(styleURL(m.id));
      if (m.group === 'online') {
        const srcId = m.id.replace('online:', '');
        const resp = await fetchWithTimeout(`${tileBase}/online/${srcId}/2/1/1?probe=1`, 20000);
        if (!resp.ok) throw new Error('瓦片探测失败');
      }
      kept.push(m);
    } catch (e) {
      removedNames.push(m.name || m.id);
    }
  }
  const curId = currentMapId;
  mapsList = kept;
  populateMapSelect();
  if (removedNames.length) {
    setStatus(`以下地图不可加载已隐藏：${removedNames.join('、')}`, 'warn');
  }
  if (mapsList.some(m => m.id === curId)) {
    mapSelect.value = curId;
  } else if (mapsList.length) {
    mapSelect.value = mapsList[0].id;
    applyBase(mapsList[0].id);
  } else {
    applyBase('');
  }
}

// ==================== GitHub 更新检查与手动升级 ====================
let updateState = null;
const UPDATE_CHECK_KEY = 'trailmap:lastUpdateCheck';

function setUpdateButtonState(info) {
  const btn = document.getElementById('update-available');
  btn.hidden = false;
  btn.classList.toggle('update-ready', !!info);
  btn.textContent = info ? '⬆️ 更新' : '⬆️';
  btn.title = info ? `可升级 ${updateState.latestVersion}` : '检查更新';
  btn.setAttribute('aria-label', btn.title);
}

async function checkForUpdates(force) {
  if (!window.go || !window.go.main || !window.go.main.App || !window.go.main.App.CheckForUpdate) return false;
  if (!force && appConfig && appConfig.ui && appConfig.ui.checkUpdates === false) return null;
  if (!force) {
    try {
      const last = Number(localStorage.getItem(UPDATE_CHECK_KEY) || 0);
      if (last && Date.now() - last < 24 * 60 * 60 * 1000) return null;
    } catch (_) {}
  }
  try {
    const raw = await window.go.main.App.CheckForUpdate();
    const info = JSON.parse(raw);
    try { localStorage.setItem(UPDATE_CHECK_KEY, String(Date.now())); } catch (_) {}
    if (!info.available) {
      updateState = info;
      setUpdateButtonState(null);
      return info;
    }
    updateState = info;
    setUpdateButtonState(info);
    return info;
  } catch (err) {
    console.debug('更新检查失败（保持当前版本）:', err);
    if (force) setStatus('检查更新失败：请检查网络或稍后再试', 'warn');
    return false;
  }
}

async function onUpdateButtonClick() {
  const btn = document.getElementById('update-available');
  btn.disabled = true;
  try {
    const info = await checkForUpdates(true);
    showUpdateDialog(info);
  } finally {
    btn.disabled = false;
  }
}

function showUpdateDialog(result) {
  const failed = result === false;
  const info = updateState;
  if (failed) {
    document.getElementById('update-versions').textContent = '检查更新失败，请检查网络或稍后再试。';
  } else {
    if (!info) return;
    document.getElementById('update-versions').textContent =
      `当前版本：${info.currentVersion}　最新版本：${info.latestVersion}\n${info.available ? '发现新版本，可以升级。' : '当前已是最新版本。'}`;
  }
  document.getElementById('update-notes').textContent = info && info.available ? (info.body || '暂无更新说明。') : '';
  document.getElementById('update-progress').hidden = true;
  document.getElementById('update-manual').hidden = true;
  document.getElementById('update-open-folder').hidden = true;
  const btn = document.getElementById('update-download');
  btn.disabled = false;
  btn.textContent = '下载更新包';
  btn.hidden = failed || !info || !info.available;
  document.getElementById('update-modal').hidden = false;
}

document.getElementById('update-available').addEventListener('click', onUpdateButtonClick);
document.getElementById('update-close').addEventListener('click', () => {
  document.getElementById('update-modal').hidden = true;
});
document.getElementById('update-release').addEventListener('click', async () => {
  if (!updateState) return;
  try {
    await window.go.main.App.OpenUpdateReleasePage(updateState.htmlURL);
  } catch (err) {
    setStatus('打开发布页面失败: ' + (err.message || err), 'warn');
  }
});
document.getElementById('update-download').addEventListener('click', async () => {
  if (!updateState) return;
  const btn = document.getElementById('update-download');
  const progress = document.getElementById('update-progress');
  btn.disabled = true;
  btn.textContent = '下载中…';
  progress.textContent = '正在下载更新包及 SHA-256 校验文件…';
  progress.hidden = false;
  try {
    const raw = await window.go.main.App.DownloadUpdate(
      updateState.asset.url, updateState.asset.name, updateState.checksum.url);
    const result = JSON.parse(raw);
    updateState.downloadPath = result.path;
    progress.textContent = `更新包已下载并通过 SHA-256 校验：${updateState.downloadPath}`;
    const manual = document.getElementById('update-manual');
    manual.textContent = updateState.platform === 'darwin'
      ? '手动替换步骤：\n1. 退出 TrailMap。\n2. 打开下载的 DMG。\n3. 将 TrailMap.app 拖入 Applications 并选择替换。\n4. 重新启动 TrailMap。'
      : '手动替换步骤：\n1. 退出 TrailMap。\n2. 解压下载的 ZIP。\n3. 用新的 TrailMap.exe 替换原程序。\n4. 重新启动 TrailMap。';
    manual.hidden = false;
    document.getElementById('update-open-folder').hidden = false;
    btn.textContent = '已下载';
  } catch (err) {
    progress.textContent = '下载或校验失败：' + (err.message || err);
    btn.disabled = false;
    btn.textContent = '重新下载';
  }
});
document.getElementById('update-open-folder').addEventListener('click', async () => {
  if (!updateState || !updateState.downloadPath) return;
  try {
    await window.go.main.App.OpenUpdateDownloadDir(updateState.downloadPath);
  } catch (err) {
    setStatus('打开下载目录失败: ' + (err.message || err), 'warn');
  }
});
