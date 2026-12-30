'use strict';

const TIME_GANTT_TITLE = '选手通过点位时间甘特图';

function ganttEscape(v) {
  return String(v == null ? '' : v).replace(/[&<>"']/g, ch => ({
    '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;',
  })[ch]);
}

function ganttDuration(min) {
  const t = Math.max(0, Math.round(min));
  const h = Math.floor(t / 60), m = t % 60;
  return h > 0 ? `${h}h${String(m).padStart(2, '0')}` : `${m}m`;
}

function ganttClockMinute(absMin) {
  const rem = ((Math.round(absMin) % 1440) + 1440) % 1440;
  return `${String(Math.floor(rem / 60)).padStart(2, '0')}:${String(rem % 60).padStart(2, '0')}`;
}

function ganttDayLabel(day) {
  if (day <= 0) return '比赛日';
  if (day === 1) return '次日';
  return `第${day + 1}天`;
}

function ganttShortName(name, maxLen) {
  const chars = Array.from(String(name || ''));
  return chars.length > maxLen ? chars.slice(0, maxLen - 1).join('') + '…' : chars.join('');
}

function timeGanttData(state, entryName) {
  if (!state || !state.computed || !Array.isArray(state.result) || !state.inputs) {
    throw new Error('请先完成用时分析计算');
  }
  const startMin = state.inputs.startMin;
  const rows = [];
  let eliteCum = 0, cutoffCum = 0, planCum = 0, accKm = 0;
  const first = state.skipFirst ? 1 : 0;
  for (let i = first; i < state.rows.length; i++) {
    const r = state.rows[i], res = state.result[i];
    if (!res) continue;
    eliteCum += res.eliteMin;
    cutoffCum += res.cutoffMin;
    accKm += r.segKm;
    let planAt = null;
    if (res.planMin !== null && res.planMin !== undefined) {
      planCum += res.planMin;
      planAt = startMin + planCum;
    }
    const eliteAt = startMin + eliteCum;
    const cutoffAt = startMin + cutoffCum;
    rows.push({
      name: r.name,
      accKm,
      eliteAt,
      cutoffAt,
      planAt,
      eliteClock: res.eliteClock,
      cutoffClock: res.cutoffClock,
      planClock: res.planClock || '',
      windowMin: Math.max(0, cutoffAt - eliteAt),
    });
  }
  if (!rows.length) throw new Error('没有可生成甘特图的点位');
  let longest = rows[0];
  for (const r of rows) if (r.windowMin > longest.windowMin) longest = r;
  return {
    title: TIME_GANTT_TITLE,
    entryName: entryName || '',
    rows,
    startMin,
    endMin: rows[rows.length - 1].cutoffAt,
    totalKm: accKm,
    hasPlan: rows.some(r => r.planAt !== null),
    longestName: longest.name,
    longestMin: longest.windowMin,
  };
}

function buildTimeGanttSVG(data) {
  const width = 1440, rowH = 64;
  const timelineX = 378, timelineW = 894, durationX = 1330;
  const bodyY = 378, footerY = bodyY + data.rows.length * rowH + 24;
  const height = footerY + 164;
  const span = Math.max(1, data.endMin - data.startMin);
  const tickStep = span <= 36 * 60 ? 120 : span <= 72 * 60 ? 240 : 360;
  const axisMin = Math.floor(data.startMin / tickStep) * tickStep;
  const axisMax = Math.max(axisMin + tickStep, Math.ceil(data.endMin / tickStep) * tickStep);
  const xAt = min => timelineX + (min - axisMin) / (axisMax - axisMin) * timelineW;
  const out = [];
  const add = s => out.push(s);
  const text = (x, y, value, cls, anchor) =>
    add(`<text x="${x.toFixed(2)}" y="${y.toFixed(2)}" class="${cls || ''}"${anchor ? ` text-anchor="${anchor}"` : ''}>${ganttEscape(value)}</text>`);

  add(`<svg xmlns="http://www.w3.org/2000/svg" width="${width}" height="${height}" viewBox="0 0 ${width} ${height}" role="img" aria-label="${TIME_GANTT_TITLE}">`);
  add(`<title>${TIME_GANTT_TITLE}</title>`);
  add(`<desc>根据 TrailMap 用时分析结果生成，共 ${data.rows.length} 个点位。横条从精英通过时间延伸到最晚通过时间。</desc>`);
  add(`<defs>
    <linearGradient id="hero-bg" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#1b1917"/><stop offset="0.62" stop-color="#151311"/><stop offset="1" stop-color="#3a1420"/></linearGradient>
    <linearGradient id="bar-bg" x1="0" y1="0" x2="1" y2="0"><stop offset="0" stop-color="#8e1730"/><stop offset="1" stop-color="#c22c4b"/></linearGradient>
    <filter id="card-shadow" x="-10%" y="-10%" width="120%" height="130%"><feDropShadow dx="0" dy="8" stdDeviation="14" flood-color="#362417" flood-opacity="0.13"/></filter>
    <style>
      text{font-family:"PingFang SC","Microsoft YaHei","Noto Sans CJK SC",sans-serif;fill:#1e1a17}
      .hero-title{font-family:"Songti SC","STSong","Noto Serif CJK SC",serif;font-size:43px;font-weight:700;fill:#fff9f1;letter-spacing:2px}
      .hero-sub{font-size:13px;fill:#c8bdb0}.kicker{font-size:11px;font-weight:600;fill:#d2c7ba;letter-spacing:2px}
      .stat-num{font-family:"Songti SC","STSong",serif;font-size:28px;font-weight:700;fill:#fff9f1}.stat-label{font-size:10px;fill:#aa9e92}
      .section-title{font-family:"Songti SC","STSong","Noto Serif CJK SC",serif;font-size:24px;font-weight:700}.section-sub{font-size:12px;fill:#7d7266}
      .axis{font-size:11px;fill:#675c50}.day{font-size:12px;font-weight:700;fill:#51463b}.point{font-size:14px;font-weight:600}.meta{font-size:10.5px;fill:#8a7e70}
      .index{font-size:10px;fill:#a09486}.duration{font-size:12px;font-weight:700;fill:#675c50}.bar-text{font-size:10.5px;font-weight:600;fill:#fff}.bar-out{font-size:10.5px;font-weight:600;fill:#8e1730}
      .summary-title{font-family:"Songti SC","STSong",serif;font-size:21px;font-weight:700}.summary-num{font-size:22px;font-weight:700;fill:#8e1730}.summary-label{font-size:10px;fill:#7d7266}.footnote{font-size:10px;fill:#8a7e70}
      .passage-bar{fill:url(#bar-bg)}.grid{stroke:#d8cec1;stroke-width:1;stroke-opacity:.48}.day-grid{stroke:#bfb2a2;stroke-width:1.2;stroke-opacity:.72}
      .emoji-marker{font-family:"Apple Color Emoji","Segoe UI Emoji","Noto Color Emoji",sans-serif;font-size:18px}.legend{font-size:11px;fill:#675c50}
    </style>
  </defs>`);
  add(`<rect width="${width}" height="${height}" fill="#f2ede5"/>`);
  add('<rect width="1440" height="246" fill="url(#hero-bg)"/>');
  add('<path d="M56 34h24" stroke="#ff6b7a" stroke-width="3"/>');
  text(92, 39, 'TRAIL_MAP · 用时分析', 'kicker');
  text(56, 99, TIME_GANTT_TITLE, 'hero-title');
  text(58, 132, data.entryName ? `线路：${data.entryName}` : '根据当前用时分析计算结果生成', 'hero-sub');
  text(58, 159, '最早到达（🏃 精英通过） → 中途点位最晚经过（🚶 关门参考时间） · 时间条表示点位通行窗口', 'hero-sub');
  const stats = [
    [data.rows.length, '点位 / 含终点'],
    [`${Math.round(data.totalKm * 10) / 10} km`, '累计里程'],
    [ganttDuration(data.endMin - data.startMin), '全程时间跨度'],
  ];
  stats.forEach((s, i) => {
    const x = 1030 + i * 138;
    text(x, 83, s[0], 'stat-num');
    text(x, 108, s[1], 'stat-label');
  });

  add(`<rect x="40" y="190" width="1360" height="${height - 230}" rx="18" fill="#fffdf9" filter="url(#card-shadow)"/>`);
  text(70, 236, TIME_GANTT_TITLE, 'section-title');
  text(70, 263, `${data.rows.length} 个点位 · ${ganttDayLabel(0)} ${ganttClockMinute(data.startMin)} 出发 → ${data.rows[data.rows.length - 1].cutoffClock}`, 'section-sub');
  add('<rect x="994" y="252" width="34" height="8" rx="4" fill="url(#bar-bg)"/>');
  text(1038, 261, '通行时段', 'legend');
  text(1129, 263, '🏃', 'emoji-marker', 'middle');
  text(1147, 261, '精英通过', 'legend');
  text(1237, 263, '🚶', 'emoji-marker', 'middle');
  text(1255, 261, '最晚经过', 'legend');
  if (data.hasPlan) {
    text(1347, 263, '👇', 'emoji-marker', 'middle');
    text(1360, 261, '计划', 'legend');
  }

  const dayStart = Math.floor(axisMin / 1440) * 1440;
  for (let day = dayStart; day < axisMax; day += 1440) {
    const from = Math.max(axisMin, day), to = Math.min(axisMax, day + 1440);
    if (to <= from) continue;
    const x0 = xAt(from), x1 = xAt(to);
    add(`<rect x="${x0}" y="292" width="${x1 - x0}" height="44" fill="${Math.floor(day / 1440) % 2 === 0 ? '#faf6ef' : '#f2ece3'}"/>`);
    text((x0 + x1) / 2, 318, ganttDayLabel(Math.floor(day / 1440)), 'day', 'middle');
  }
  for (let t = axisMin; t <= axisMax; t += tickStep) {
    const x = xAt(t);
    add(`<line x1="${x}" y1="336" x2="${x}" y2="${bodyY + data.rows.length * rowH}" class="${t % 1440 === 0 ? 'day-grid' : 'grid'}"/>`);
    text(x, 357, ganttClockMinute(t), 'axis', 'middle');
  }
  text(72, 357, '点位 / 累计里程', 'axis');
  text(durationX, 357, '窗口时长', 'axis', 'middle');

  data.rows.forEach((r, i) => {
    const y = bodyY + i * rowH;
    if (i % 2 === 0) add(`<rect x="56" y="${y}" width="1328" height="${rowH}" fill="#faf6ef" fill-opacity=".62"/>`);
    const accKm = Math.round(r.accKm * 10) / 10;
    const cutoffLabel = i === data.rows.length - 1 ? '终点关门' : '关门参考时间';
    const aria = `${r.name}，累计 ${accKm} 公里，精英通过 ${r.eliteClock}，${cutoffLabel} ${r.cutoffClock}，窗口时长 ${ganttDuration(r.windowMin)}`;
    add(`<g class="passage-row" data-name="${ganttEscape(r.name)}" data-acc-km="${accKm}" data-elite="${ganttEscape(r.eliteClock)}" data-cutoff="${ganttEscape(r.cutoffClock)}" data-cutoff-label="${cutoffLabel}" data-plan="${ganttEscape(r.planClock)}" data-window="${ganttDuration(r.windowMin)}">`);
    text(72, y + 27, String(i + 1).padStart(2, '0'), 'index');
    text(105, y + 27, ganttShortName(r.name, 22), 'point');
    text(105, y + 47, `累计 ${accKm} km`, 'meta');
    const x0 = xAt(r.eliteAt), x1 = xAt(r.cutoffAt), barW = Math.max(4, x1 - x0);
    add(`<rect class="passage-bar" x="${x0.toFixed(2)}" y="${y + 20}" width="${barW.toFixed(2)}" height="25" rx="7" tabindex="0" role="img" aria-label="${ganttEscape(aria)}"/>`);
    text(x0 - 14, y + 39, '🏃', 'emoji-marker', 'middle');
    text(x1 + 14, y + 39, '🚶', 'emoji-marker', 'middle');
    if (barW >= 180) {
      text(x0 + 10, y + 36, r.eliteClock, 'bar-text');
      text(x1 - 10, y + 36, r.cutoffClock, 'bar-text', 'end');
    } else {
      const leftRoom = x0 - timelineX, rightRoom = timelineX + timelineW - x1;
      if (leftRoom >= 96) text(x0 - 30, y + 36, r.eliteClock, 'bar-out', 'end');
      else text(x0 + 10, y + 36, r.eliteClock, 'bar-text');
      if (rightRoom >= 96) text(x1 + 30, y + 36, r.cutoffClock, 'bar-out');
      else text(x1 - 10, y + 36, r.cutoffClock, 'bar-text', 'end');
    }
    if (r.planAt !== null) {
      const px = xAt(r.planAt);
      add(`<text x="${px.toFixed(2)}" y="${y + 19}" class="emoji-marker" text-anchor="middle"><title>计划通过 ${ganttEscape(r.planClock)}</title>👇</text>`);
    }
    text(durationX, y + 37, ganttDuration(r.windowMin), 'duration', 'middle');
    add('</g>');
  });

  text(72, footerY + 24, `${data.rows.length} 个点位，${data.rows.length} 个通行时段`, 'summary-title');
  const cards = [
    [`${Math.round(data.totalKm * 10) / 10} km`, '线路累计里程'],
    [ganttDuration(data.endMin - data.startMin), '出发至终点关门'],
    [ganttDuration(data.longestMin), '最长点位通行窗口'],
    [ganttShortName(data.longestName, 15), '最长窗口对应点位'],
  ];
  cards.forEach((c, i) => {
    const x = 72 + i * 326;
    add(`<rect x="${x}" y="${footerY + 42}" width="306" height="66" rx="10" fill="#faf6ef" stroke="#e4dbcf"/>`);
    add(`<rect x="${x}" y="${footerY + 42}" width="3" height="66" rx="1.5" fill="#b01e3c"/>`);
    text(x + 16, footerY + 70, c[0], 'summary-num');
    text(x + 16, footerY + 93, c[1], 'summary-label');
  });
  text(72, height - 22, '数据来源：TrailMap 当前“用时分析”计算结果。最早到达=🏃精英通过，中途点位最晚经过=🚶关门参考时间（终点为关门时间）；计划通过以👇标记。数据仅作参考。', 'footnote');
  add('</svg>');
  return { svg: out.join('\n'), width, height };
}

function buildTimeGanttHTML(svg) {
  return `<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="UTF-8">
<meta name="viewport" content="width=device-width, initial-scale=1.0">
<meta name="generator" content="TrailMap">
<title>${TIME_GANTT_TITLE}</title>
<style>
  *{box-sizing:border-box}html{background:#f2ede5}body{margin:0;min-width:320px}.page{width:100%;max-width:1440px;margin:0 auto}
  svg{display:block;width:100%;height:auto}.passage-bar{cursor:pointer;outline:none}.passage-bar:hover,.passage-bar:focus{filter:brightness(1.08)}
  .gantt-tooltip{position:fixed;left:0;top:0;z-index:100;width:max-content;max-width:340px;padding:14px 16px 13px;border-radius:12px;color:#f8f2e9;background:rgba(24,21,19,.97);box-shadow:0 18px 42px rgba(20,12,6,.32);font-family:"PingFang SC","Microsoft YaHei",sans-serif;opacity:0;visibility:hidden;pointer-events:none;transition:opacity .12s ease}
  .gantt-tooltip.show{opacity:1;visibility:visible}.tip-head{margin-bottom:10px;font-size:13px;font-weight:700;line-height:1.5}
  .tip-grid{display:grid;grid-template-columns:112px 1fr;gap:6px 10px;margin:0;font-size:11.5px;line-height:1.55}.tip-grid dt{color:#afa498}.tip-grid dd{margin:0;color:#fcf8f1;font-weight:500;white-space:nowrap}
  .tip-note{margin-top:10px;padding-top:9px;border-top:1px solid rgba(255,255,255,.13);color:#d9c9b8;font-size:10.5px;line-height:1.65;white-space:normal}
  @media print{body{background:#fff}.page{max-width:none}.gantt-tooltip{display:none}}
</style>
</head>
<body><main class="page">${svg}</main><div class="gantt-tooltip" id="gantt-tooltip" role="tooltip" aria-hidden="true"></div>
<script>
(() => {
  const tip = document.getElementById('gantt-tooltip');
  let activeBar = null;
  const el = (tag, cls, value) => {
    const node = document.createElement(tag);
    if (cls) node.className = cls;
    node.textContent = value;
    return node;
  };
  const place = (x, y) => {
    const pad = 12, w = tip.offsetWidth, h = tip.offsetHeight;
    let left = x + 18, top = y + 18;
    if (left + w > window.innerWidth - pad) left = x - w - 18;
    if (top + h > window.innerHeight - pad) top = y - h - 18;
    left = Math.max(pad, Math.min(left, window.innerWidth - w - pad));
    top = Math.max(pad, Math.min(top, window.innerHeight - h - pad));
    tip.style.transform = 'translate3d(' + Math.round(left) + 'px,' + Math.round(top) + 'px,0)';
  };
  const hide = () => {
    activeBar = null;
    tip.classList.remove('show');
    tip.setAttribute('aria-hidden', 'true');
  };
  const show = (bar, x, y) => {
    activeBar = bar;
    const d = bar.closest('.passage-row').dataset;
    tip.replaceChildren(el('div', 'tip-head', d.name));
    const grid = el('dl', 'tip-grid', '');
    const add = (label, value) => {
      grid.appendChild(el('dt', '', label));
      grid.appendChild(el('dd', '', value));
    };
    add('累计里程', d.accKm + ' km');
    add('🏃 精英通过', d.elite);
    add('🚶 ' + d.cutoffLabel, d.cutoff);
    if (d.plan) add('👇 计划通过', d.plan);
    add('窗口时长', d.window);
    tip.appendChild(grid);
    const isFinish = d.cutoffLabel === '终点关门';
    tip.appendChild(el('div', 'tip-note', isFinish
      ? '此处为终点关门时间；精英通过与计划通过仍来自当前用时分析计算。'
      : '关门参考时间是最晚完赛选手经过此点位的计算参考，并非站点或检查点的官方关门时间。'));
    tip.classList.add('show');
    tip.setAttribute('aria-hidden', 'false');
    place(x, y);
  };
  document.querySelectorAll('.passage-bar').forEach(bar => {
    bar.addEventListener('mouseover', ev => show(bar, ev.clientX, ev.clientY));
    bar.addEventListener('pointerover', ev => show(bar, ev.clientX, ev.clientY));
    const move = ev => {
      if (activeBar === bar) place(ev.clientX, ev.clientY);
      else show(bar, ev.clientX, ev.clientY);
    };
    bar.addEventListener('mousemove', move);
    bar.addEventListener('pointermove', move);
    bar.addEventListener('mouseout', hide);
    bar.addEventListener('pointerout', hide);
    bar.addEventListener('focus', () => {
      const r = bar.getBoundingClientRect();
      show(bar, r.left + r.width / 2, r.top);
    });
    bar.addEventListener('blur', hide);
  });
  window.addEventListener('scroll', hide, { passive: true });
  window.addEventListener('resize', hide);
})();
</script></body>
</html>`;
}

function timeGanttPNGDataURL(svg, width, height) {
  return new Promise((resolve, reject) => {
    const url = URL.createObjectURL(new Blob([svg], { type: 'image/svg+xml;charset=utf-8' }));
    const img = new Image();
    img.onload = () => {
      try {
        const canvas = document.createElement('canvas');
        canvas.width = width;
        canvas.height = height;
        const ctx = canvas.getContext('2d');
        ctx.fillStyle = '#f2ede5';
        ctx.fillRect(0, 0, width, height);
        ctx.drawImage(img, 0, 0, width, height);
        resolve(canvas.toDataURL('image/png'));
      } catch (err) {
        reject(err);
      } finally {
        URL.revokeObjectURL(url);
      }
    };
    img.onerror = () => {
      URL.revokeObjectURL(url);
      reject(new Error('甘特图 SVG 渲染失败'));
    };
    img.src = url;
  });
}
