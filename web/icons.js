'use strict';
// Namakaran's own line icons, drawn on a 24 by 24 grid.
const ICONS = {
  ready: 'M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18zM8 12.3l2.8 2.7L16 9.5',
  check: 'M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18zM9.6 9.7a2.5 2.5 0 1 1 3.6 2.2c-.8.4-1.2.9-1.2 1.7M12 16.7v.01',
  copies: 'M10 8h7a2 2 0 0 1 2 2v8.5a2 2 0 0 1-2 2h-7a2 2 0 0 1-2-2V10a2 2 0 0 1 2-2zM5 15.5V5.8a2 2 0 0 1 2-2h7.5',
  folder: 'M3.5 7.5a2 2 0 0 1 2-2h4l2 2.2h7a2 2 0 0 1 2 2v7.8a2 2 0 0 1-2 2h-13a2 2 0 0 1-2-2z',
  reveal: 'M20.5 11V9.7a2 2 0 0 0-2-2h-7l-2-2.2h-4a2 2 0 0 0-2 2v10a2 2 0 0 0 2 2H10M16 12.5a3.4 3.4 0 1 0 0 6.8 3.4 3.4 0 0 0 0-6.8zM18.5 18.4l2.5 2.5',
  settings: 'M4 7.5h7.5M16.5 7.5H20M4 16.5h3.5M12.5 16.5H20M14 5a2.5 2.5 0 1 0 0 5 2.5 2.5 0 0 0 0-5zM10 14a2.5 2.5 0 1 0 0 5 2.5 2.5 0 0 0 0-5z',
  scan: 'M19.6 10.8A7.7 7.7 0 0 0 5.9 7.4L4.4 9.2M4.4 4.9v4.3h4.3M4.4 13.2a7.7 7.7 0 0 0 13.7 3.4l1.5-1.8M19.6 19.1v-4.3h-4.3',
  pause: 'M9 6v12M15 6v12',
  play: 'M8.5 5.8v12.4L18.5 12z',
  trash: 'M5 7h14M10 7V4.8h4V7M6.8 7l.9 12.2h8.6L17.2 7M10.4 10.5v5.2M13.6 10.5v5.2',
  undo: 'M8.5 5L4.5 9l4 4M4.5 9H14a5.2 5.2 0 0 1 0 10.4H8.5',
  plus: 'M12 5v14M5 12h14',
  close: 'M6.5 6.5l11 11M17.5 6.5l-11 11',
  chevron: 'M9.5 6.5l5.5 5.5-5.5 5.5',
  back: 'M14.5 6.5L9 12l5.5 5.5',
  ai: 'M10.5 4.5l1.8 4.9 4.9 1.8-4.9 1.8-1.8 4.9-1.8-4.9-4.9-1.8 4.9-1.8zM18.3 15.2v4.6M16 17.5h4.6',
  power: 'M12 3.8v8M7.2 6.9a7.2 7.2 0 1 0 9.6 0',
  warn: 'M12 4.2l8.6 15H3.4zM12 10v4.4M12 16.9v.01',
  doc: 'M7 3.5h6.5l5 5V19A1.5 1.5 0 0 1 17 20.5H7A1.5 1.5 0 0 1 5.5 19V5A1.5 1.5 0 0 1 7 3.5zM13.5 3.5v5h5M9 13h6M9 16.5h4',
  file: 'M7 3.5h6.5l5 5V19A1.5 1.5 0 0 1 17 20.5H7A1.5 1.5 0 0 1 5.5 19V5A1.5 1.5 0 0 1 7 3.5zM13.5 3.5v5h5',
  image: 'M5.5 5h13a2 2 0 0 1 2 2v10a2 2 0 0 1-2 2h-13a2 2 0 0 1-2-2V7a2 2 0 0 1 2-2zM9 8.5a1.6 1.6 0 1 0 0 3.2 1.6 1.6 0 0 0 0-3.2zM4 17.5l5-4 3.2 2.6 3.3-3 4.8 4.2',
  sheet: 'M6 4.5h12a2 2 0 0 1 2 2v11a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2v-11a2 2 0 0 1 2-2zM4 9.5h16M4 14.5h16M10 9.5v10',
  slides: 'M5 5h14a1.5 1.5 0 0 1 1.5 1.5v8A1.5 1.5 0 0 1 19 16H5a1.5 1.5 0 0 1-1.5-1.5v-8A1.5 1.5 0 0 1 5 5zM12 16v4M8.5 20h7',
  video: 'M5.5 6.5h8a2 2 0 0 1 2 2v7a2 2 0 0 1-2 2h-8a2 2 0 0 1-2-2v-7a2 2 0 0 1 2-2zM15.5 10.8l5-2.8v8l-5-2.8',
};

function icon(name, cls) {
  const NS = 'http://www.w3.org/2000/svg', s = document.createElementNS(NS, 'svg'), p = document.createElementNS(NS, 'path');
  s.setAttribute('viewBox', '0 0 24 24'); s.setAttribute('aria-hidden', 'true'); s.setAttribute('class', 'ic' + (cls ? ' ' + cls : ''));
  p.setAttribute('d', ICONS[name] || ICONS.file); s.append(p);
  return s;
}
