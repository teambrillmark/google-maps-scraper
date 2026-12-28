// Moves leads from the "Lead Inbox" folder in My Drive into this spreadsheet,
// 100 per tab: "Leads 1", "Leads 2" and so on. Run setup once.
const INBOX = 'Lead Inbox';
const PER_TAB = 100;
const HEADER = ['Business', 'Email', 'Phone', 'Website', 'Best Service', 'Other Services', 'Why', 'Priority', 'Category',
  'City', 'State', 'Address', 'Rating', 'Reviews', 'Platform', 'Keyword', 'Google Maps', 'Found On', 'ID'];

function setup() {
  ScriptApp.getProjectTriggers()
    .filter(trigger => trigger.getHandlerFunction() === 'importLeads')
    .forEach(trigger => ScriptApp.deleteTrigger(trigger));
  ScriptApp.newTrigger('importLeads').timeBased().everyMinutes(5).create();
  importLeads();
}

function importLeads() {
  const lock = LockService.getScriptLock();
  if (!lock.tryLock(1000)) return;
  try {
    const folders = DriveApp.getRootFolder().getFoldersByName(INBOX);
    while (folders.hasNext()) {
      const files = folders.next().getFiles();
      while (files.hasNext()) {
        const file = files.next();
        if (!/^leads-.*\.json$/.test(file.getName())) continue;
        const result = addLeads(JSON.parse(file.getBlob().getDataAsString('UTF-8')));
        // Only after the rows are in the sheet. Adding a file twice is harmless.
        file.setTrashed(true);
        console.log(file.getName() + ': ' + JSON.stringify(result));
      }
    }
  } finally {
    lock.releaseLock();
  }
}

function addLeads(rows) {
  const book = SpreadsheetApp.getActiveSpreadsheet();
  const tabs = book.getSheets()
    .map(sheet => ({sheet, number: Number((sheet.getName().match(/^Leads (\d+)$/) || [])[1])}))
    .filter(tab => tab.number)
    .sort((a, b) => a.number - b.number);

  // Skip leads whose ID or email is already here, so nothing is added twice.
  const seen = new Set();
  const keys = row => [row[HEADER.length - 1], ...String(row[1]).split(', ')].map(String);
  tabs.forEach(({sheet}) => {
    const count = sheet.getLastRow() - 1;
    if (count > 0) sheet.getRange(2, 1, count, HEADER.length).getValues().forEach(row => keys(row).forEach(key => seen.add(key)));
  });
  let fresh = rows.filter(row => {
    const repeated = keys(row).some(key => seen.has(key));
    keys(row).forEach(key => seen.add(key));
    return !repeated;
  });
  const added = fresh.length;

  let last = tabs[tabs.length - 1];
  while (fresh.length) {
    let used = last ? Math.max(last.sheet.getLastRow() - 1, 0) : PER_TAB;
    if (used >= PER_TAB) {
      last = newTab(book, last ? last.number + 1 : 1);
      used = 0;
    }
    const part = fresh.slice(0, PER_TAB - used).map(row => row.map(cell));
    last.sheet.getRange(used + 2, 1, part.length, HEADER.length).setValues(part);
    fresh = fresh.slice(part.length);
  }
  SpreadsheetApp.flush();
  return {added, skipped: rows.length - added, tab: last ? last.sheet.getName() : ''};
}

function newTab(book, number) {
  const name = 'Leads ' + number;
  const first = book.getSheets()[0];
  const empty = number === 1 && book.getSheets().length === 1 && first.getLastRow() === 0;
  const sheet = empty ? first.setName(name) : book.insertSheet(name, book.getSheets().length);
  sheet.getRange(1, 1, 1, HEADER.length).setValues([HEADER]).setFontWeight('bold');
  sheet.setFrozenRows(1);
  return {sheet, number};
}

// Text such as "+1512-555-0100" would otherwise be read as a formula.
function cell(value) {
  return /^[=+\-@']/.test(value) ? "'" + value : value;
}
