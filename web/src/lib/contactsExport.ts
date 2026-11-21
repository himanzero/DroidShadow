import type { ContactRecord } from './api';

function escapeVCardValue(val: string): string {
  return val
    .replace(/\\/g, '\\\\')
    .replace(/\r\n|\r|\n/g, '\\n')
    .replace(/;/g, '\\;')
    .replace(/,/g, '\\,');
}

function escapeCSVCell(val: string): string {
  if (/[",\r\n]/.test(val)) {
    return `"${val.replace(/"/g, '""')}"`;
  }
  return val;
}

/**
 * Serializes ContactRecord entries into a standard vCard 3.0 (.vcf) string
 * compatible with Android Contacts, iOS Contacts, and macOS Contacts.
 */
export function buildContactsVCard(contacts: ContactRecord[]): string {
  const cards: string[] = [];

  for (const c of contacts) {
    const fn = (c.display_name || '').trim() || 'Unnamed Contact';
    const lines: string[] = [
      'BEGIN:VCARD',
      'VERSION:3.0',
      `FN;CHARSET=UTF-8:${escapeVCardValue(fn)}`,
      `N;CHARSET=UTF-8:;${escapeVCardValue(fn)};;;`,
    ];

    if (c.nickname?.trim()) {
      lines.push(`NICKNAME;CHARSET=UTF-8:${escapeVCardValue(c.nickname.trim())}`);
    }
    if (c.organization?.trim()) {
      lines.push(`ORG;CHARSET=UTF-8:${escapeVCardValue(c.organization.trim())}`);
    }
    if (c.title?.trim()) {
      lines.push(`TITLE;CHARSET=UTF-8:${escapeVCardValue(c.title.trim())}`);
    }
    for (const ph of c.phones ?? []) {
      const clean = String(ph).trim();
      if (clean) {
        lines.push(`TEL;TYPE=CELL:${clean}`);
      }
    }
    for (const em of c.emails ?? []) {
      const clean = String(em).trim();
      if (clean) {
        lines.push(`EMAIL;TYPE=INTERNET:${clean}`);
      }
    }
    for (const addr of c.addresses ?? []) {
      const clean = String(addr).trim();
      if (clean) {
        lines.push(`ADR;TYPE=HOME;CHARSET=UTF-8:;;${escapeVCardValue(clean)};;;;`);
      }
    }
    for (const site of c.websites ?? []) {
      const clean = String(site).trim();
      if (clean) {
        lines.push(`URL:${clean}`);
      }
    }

    const extraNotes: string[] = [];
    if (c.note?.trim()) {
      extraNotes.push(c.note.trim());
    }
    for (const ev of c.events ?? []) {
      const clean = String(ev).trim();
      if (!clean) continue;
      const bdayMatch = /^Birthday:\s*(.+)$/i.exec(clean);
      if (bdayMatch) {
        lines.push(`BDAY:${bdayMatch[1].trim()}`);
      } else {
        extraNotes.push(clean);
      }
    }
    if (extraNotes.length > 0) {
      lines.push(`NOTE;CHARSET=UTF-8:${escapeVCardValue(extraNotes.join('\n'))}`);
    }

    lines.push('END:VCARD');
    cards.push(lines.join('\r\n'));
  }

  return cards.join('\r\n') + (cards.length > 0 ? '\r\n' : '');
}

/**
 * Serializes ContactRecord entries into a UTF-8 BOM CSV string for Excel / Numbers.
 */
export function buildContactsCSV(contacts: ContactRecord[]): string {
  const header = [
    'Name',
    'Nickname',
    'Organization',
    'Title',
    'Phones',
    'Emails',
    'Addresses',
    'Websites',
    'Events',
    'Note',
  ];
  const rows: string[] = [header.join(',')];

  for (const c of contacts) {
    const cols = [
      c.display_name ?? '',
      c.nickname ?? '',
      c.organization ?? '',
      c.title ?? '',
      (c.phones ?? []).join(' | '),
      (c.emails ?? []).join(' | '),
      (c.addresses ?? []).join(' | '),
      (c.websites ?? []).join(' | '),
      (c.events ?? []).join(' | '),
      c.note ?? '',
    ];
    rows.push(cols.map(escapeCSVCell).join(','));
  }

  return '\uFEFF' + rows.join('\r\n') + '\r\n';
}

export function downloadTextFile(filename: string, content: string, mimeType: string): void {
  const blob = new Blob([content], { type: mimeType });
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  a.remove();
  window.setTimeout(() => URL.revokeObjectURL(url), 1000);
}
