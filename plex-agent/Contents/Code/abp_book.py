# coding: utf-8
# Added for abp on 2026-12-27. Distributed with Audnexus under GPL-3.0.
from __future__ import unicode_literals

import datetime
import errno
import hashlib
import io
import json
import os

try:
    text = unicode
except NameError:
    text = str


def as_text(value):
    if value is not None and not isinstance(value, text):
        return value.decode('utf-8')
    return value


def folder_of(media):
    try:
        for part in media.tree.all_parts():
            if part.file:
                return os.path.dirname(as_text(part.file))
    except AttributeError:
        pass
    try:
        for part in media.all_parts():
            if part.file:
                return os.path.dirname(as_text(part.file))
    except AttributeError:
        pass
    try:
        for track in media.tracks:
            for item in track.items:
                for part in item.parts:
                    if part.file:
                        return os.path.dirname(as_text(part.file))
    except AttributeError:
        pass
    return None


def load(path):
    try:
        with io.open(path, 'r', encoding='utf-8') as stream:
            value = json.load(stream)
        if not isinstance(value, dict) or value.get('version') != 1:
            raise ValueError('unsupported document')
        return value, None
    except IOError as exc:
        if exc.errno == errno.ENOENT:
            return None, None
        return None, '%s: %s' % (path, exc)
    except (ValueError, UnicodeError) as exc:
        return None, '%s: %s' % (path, exc)


def load_book(folder):
    if not folder:
        return None, None
    path = os.path.join(folder, 'audiobook.json')
    book, error = load(path)
    if book is None:
        return None, error
    try:
        for value in (book['id'], book['details']['title'], book['details']['file_under'],
                      book['details']['language'], book['audio']['file']):
            if not isinstance(value, text) or not value:
                raise ValueError('missing book field')
        if not book['final_chapters']['list']:
            raise ValueError('missing chapters')
        fields = album_fields(book)
        if not fields['authors'] or not fields['styles']:
            raise ValueError('missing credits')
        return book, None
    except (KeyError, ValueError, AttributeError, TypeError) as exc:
        return None, '%s: %s' % (path, exc)


def load_author(folder, name):
    if not folder:
        return None, None
    for unused in range(3):
        folder = os.path.dirname(folder)
        path = os.path.join(folder, 'author.json')
        author, error = load(path)
        if error:
            return None, error
        if author is None:
            continue
        if not isinstance(author.get('name'), text) or not isinstance(author.get('bio'), text):
            return None, '%s: invalid author' % path
        if author['name'] == as_text(name) or as_text(name) in author.get('other_names', []):
            author['folder'] = folder
            return author, None
    return None, None


def album_fields(book):
    details = book['details']
    authors, narrators, moods = [], [], []
    for credit in details['credits']:
        if credit['role'] == 'author':
            authors.append(credit['name'])
        elif credit['role'] == 'narrator':
            narrators.append(credit['name'])
    title = details['title']
    sort = details.get('sort_title') or ''
    for series in details.get('series') or []:
        moods.append('Series: ' + series['name'])
        if not sort:
            sort = ('%s %s' % (series['name'], series.get('position', ''))).strip() + ' - ' + title
    date = details.get('release_date') or ''
    if date:
        date = datetime.datetime.strptime(date, '%Y-%m-%d').date()
    else:
        date = None
    return dict(title=title, subtitle=details.get('subtitle') or '', title_sort=sort or title,
                studio=details.get('publisher') or '', summary=details.get('description') or '',
                originally_available_at=date, genres=details.get('genres') or [], styles=narrators,
                authors=authors, moods=moods, year=details.get('original_year') or (date.year if date else 0))


def lookup(media, artist):
    folder = folder_of(media)
    if artist:
        try:
            name = media.artist
        except AttributeError:
            name = media.title
        value, error = load_author(folder, name)
    else:
        value, error = load_book(folder)
    return folder, value, error


def search(media, artist, log):
    folder, value, error = lookup(media, artist)
    if error:
        log.error(error)
        return True, None
    if value is None:
        try:
            if as_text(media.id).startswith("abp-"):
                log.error("%s: local metadata is missing" % folder)
                return True, None
        except AttributeError:
            pass
        return False, None
    if artist:
        name = value['name']
        key = 'abp-author-' + hashlib.sha256(name.encode('utf-8')).hexdigest()
        return True, dict(id=key, name=name, score=100)
    fields = album_fields(value)
    return True, dict(id='abp-' + value['id'], name=fields['title'], year=fields['year'], score=100)


def picture(path, metadata, proxy, key):
    with io.open(path, 'rb') as stream:
        raw = stream.read()
    if not raw:
        raise ValueError('empty picture')
    metadata.posters[key] = proxy.Media(raw, sort_order=0)
    for old in list(metadata.posters.keys()):
        if old.startswith(('http://', 'https://')):
            del metadata.posters[old]


def replace(target, values):
    target.clear()
    for value in values:
        target.add(value)


def update(media, metadata, artist, prefs, proxy, log):
    folder, value, error = lookup(media, artist)
    if error:
        log.error(error)
        return True
    if value is None:
        if as_text(metadata.id).startswith('abp-'):
            log.error('%s: local metadata is missing' % folder)
            return True
        return False
    if artist:
        path = os.path.join(value['folder'], 'author.jpg')
        name = value['name']
        sort = name
        if prefs['sort_author_by_last_name'] and ' ' in name:
            first, last = name.rsplit(' ', 1)
            sort = last + ', ' + first
        metadata.title = name
        metadata.title_sort = sort
        metadata.summary = value['bio']
        if not os.path.exists(path):
            return True
        key = 'abp-author'
    else:
        path = os.path.join(folder, 'cover.jpg')
        fields = album_fields(value)
        title = fields['title']
        if fields['subtitle'] and not prefs['simplify_title']:
            title += ': ' + fields['subtitle']
        metadata.title = title
        metadata.title_sort = fields['title_sort']
        metadata.studio = fields['studio']
        metadata.summary = fields['summary']
        metadata.originally_available_at = fields['originally_available_at']
        if not prefs['keep_existing_genres']:
            replace(metadata.genres, fields['genres'])
        replace(metadata.styles, fields['styles'])
        moods = fields['moods']
        if prefs['store_author_as_mood']:
            moods += fields['authors']
        replace(metadata.moods, moods)
        key = 'abp-cover'
    try:
        picture(path, metadata, proxy, key)
    except (IOError, ValueError) as exc:
        log.error('%s: %s' % (path, exc))
    return True
