'use strict';

function resolveNoteOptions(frontmatter = {}, settings = {}) {
  const noteValue = (key) => typeof frontmatter[key] === 'string' ? frontmatter[key].trim() : '';
  const noteSpace = noteValue('space');
  const noteParentId = noteValue('parent-id');
  return {
    space: noteSpace || (settings.space || '').trim(),
    parentId: noteParentId || (settings.parentId || '').trim(),
    spaceSource: noteSpace ? 'note' : 'default',
    parentSource: noteParentId ? 'note' : 'default',
    pageUrl: noteValue('confluence_url'),
    notifyWatchers: frontmatter.notify_watchers !== false,
  };
}

module.exports = { resolveNoteOptions };
