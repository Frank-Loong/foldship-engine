#!/usr/bin/env node
// Takes the texts of rendered pages from the translations of the WordPress plugin:
//
//   node scripts/texts.js ../Foldship
'use strict';

const fs = require('fs');
const path = require('path');

const folder = path.join(process.argv[2], 'languages');
const wanted = `%s days|Average|Board|Breadcrumbs|Calendar|Chart|Checked|Copied|Copy|Count|Dashboard|Database|Database view|Download file|Embedded content|Empty|F Y|Fill in the form|Filled in|Form|Gallery|List|M Y|Map|Maximum|Median|Minimum|Next month|No date|No entries|Previous month|Range|Search|Show data|Show more|Sum|Table|Table of contents|This diagram could not be rendered|This form is closed|This formula could not be rendered. Its source is shown.|Timeline|Title|Uncategorized|Unchecked|Unique values|Untitled|Untitled %s|Video player|View PDF document|View in Notion|Your browser cannot play this audio.|Your browser cannot play this video.`.split(
  '|'
);

const texts = {};
for (const file of fs.readdirSync(folder).filter(name => name.endsWith('.po')).sort()) {
  const locale = file.slice('foldship-'.length, -3);
  // Chinese and Portuguese differ by region; the other languages have one translation.
  const language = /^(zh|pt)_/.test(locale) ? locale.replace('_', '-') : locale.split('_')[0];
  const entries = new Map();
  for (const entry of fs.readFileSync(path.join(folder, file), 'utf8').split('\n\n')) {
    const read = name => {
      const match = entry.match(new RegExp(`^${name} ((?:".*"\\n?)+)`, 'm'));
      return match ? match[1].trim().split('\n').map(JSON.parse).join('') : '';
    };
    entries.set(read('msgid'), read('msgstr'));
  }
  const months = (month) => Array.from({ length: 12 }, (_, index) => new Intl.DateTimeFormat(language, { month, timeZone: 'UTC', calendar: 'gregory', numberingSystem: 'latn' }).format(new Date(Date.UTC(2026, index, 15))));
  const days = Array.from({ length: 7 }, (_, index) => new Intl.DateTimeFormat(language, { weekday: 'short', timeZone: 'UTC' }).format(new Date(Date.UTC(2026, 2, 1 + index))));
  texts[language] = {
    texts: Object.fromEntries(wanted.map(text => [text, entries.get(text) || text])),
    months: months('long'),
    shortMonths: months('short'),
    days,
  };
}
fs.writeFileSync(path.join(__dirname, '../internal/render/texts.json'), `${JSON.stringify(texts, null, 1)}\n`);
