# coding: utf-8
from __future__ import unicode_literals
import ast
import io
import json
import os
import shutil
import sys
import tempfile
import unittest

BASE = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
CODE = os.path.join(BASE, 'Contents', 'Code')
sys.path.insert(0, CODE)
import abp_book


class Obj(object):
    def __init__(self, **args):
        self.__dict__.update(args)


class AgentTests(unittest.TestCase):
    def setUp(self):
        self.root = tempfile.mkdtemp()
        self.folder = os.path.join(self.root, 'Álex', 'Série', 'Élan')
        os.makedirs(self.folder)
        self.book = os.path.join(self.folder, 'audiobook.json')
        self.author = os.path.join(self.root, 'Álex', 'author.json')
        self.fixture = os.path.join(BASE, '..', 'internal', 'book', 'testdata', 'step-3.json')
        shutil.copyfile(self.fixture, self.book)
        self.media = Obj(tree=Obj(all_parts=lambda: [Obj(file=os.path.join(self.folder, 'é.m4b').encode('utf-8'))]),
                         artist='Alex Stone', title='Alex Stone')
        self.errors = []
        self.results = []
        self.meta = Obj(id='old-id', title='old', genres=set(['old']), moods=set(['old']),
                        styles=set(['old']), posters={'https://images.example/old': b'old', 'custom': b'keep'})
        self.prefs = {'store_author_as_mood': True, 'keep_existing_genres': False,
                      'sort_author_by_last_name': True, 'simplify_title': False, 'compose_title': False}
        self.agent = self.load_agent()

    def tearDown(self):
        shutil.rmtree(self.root)

    def load_agent(self):
        # The real entry points run against stand-ins for Plex globals and legacy helpers.
        class Legacy(object):
            def __init__(self, *args):
                raise RuntimeError('legacy')
        import types
        for module, values in [('logging', {'Logging': lambda: Obj(error=self.errors.append, separator=lambda **kw: None)}),
                               ('search_tools', {'AlbumSearchTool': Legacy, 'ArtistSearchTool': Legacy, 'ScoreTool': Legacy}),
                               ('update_tools', {'AlbumUpdateTool': Legacy, 'ArtistUpdateTool': Legacy})]:
            mod = types.ModuleType(str(module))
            mod.__dict__.update(values)
            sys.modules[module] = mod
        scope = dict(Agent=Obj(Artist=object, Album=object), Locale=Obj(Language=Obj(English='en')),
                     Prefs=self.prefs, MetadataSearchResult=lambda **kw: Obj(**kw),
                     Proxy=Obj(Media=lambda data, **kw: data))
        with io.open(os.path.join(CODE, '__init__.py'), 'rb') as f:
            exec(compile(f.read(), 'agent', 'exec'), scope)
        return scope

    def search(self, kind):
        self.agent[kind]().search(Obj(Append=self.results.append), self.media, 'en', True)

    def update(self, kind):
        self.agent[kind]().update(self.meta, self.media, 'en', True)

    def test_preferences_group_audnexus_only_options(self):
        with io.open(os.path.join(BASE, 'Contents', 'DefaultPrefs.json'), encoding='utf-8') as f:
            prefs = json.load(f)
        self.assertEqual([p['id'] for p in prefs[:3]], ['logging_level', 'store_author_as_mood', 'compose_title'])
        for pref in prefs[3:]:
            self.assertTrue(pref['label'].startswith('AUD: '))

    def test_album(self):
        self.prefs['keep_existing_genres'] = True
        self.assertEqual(abp_book.folder_of(self.media), self.folder)
        self.search('AudiobookAlbum')
        self.assertEqual(self.results[0].id, 'abp-babcdefg')
        self.assertEqual(self.results[0].score, 100)
        with io.open(os.path.join(self.folder, 'cover.jpg'), 'wb') as f:
            f.write(b'cover')
        self.update('AudiobookAlbum')
        self.assertEqual(self.meta.title, 'A Short Walk')
        self.assertEqual(self.meta.styles, set(['Sam Bell']))
        self.assertEqual(self.meta.moods, set(['Alex Stone']))
        self.assertEqual(self.meta.genres, set())
        self.assertEqual(self.meta.posters['custom'], b'keep')
        self.assertEqual(self.meta.posters['abp-cover'], b'cover')
        self.assertNotIn('https://images.example/old', self.meta.posters)

    def test_local_title_ignores_simplify_title(self):
        with io.open(self.book, 'r', encoding='utf-8') as f:
            book = json.load(f)
        book['details']['subtitle'] = 'A guide to the city'
        book['details']['sort_title'] = 'Short Walk, A'
        with io.open(self.book, 'w', encoding='utf-8') as f:
            f.write(json.dumps(book, ensure_ascii=False))
        for simplify in (False, True):
            self.prefs['simplify_title'] = simplify
            self.update('AudiobookAlbum')
            self.assertEqual(self.meta.title, book['details']['title'])
            self.assertEqual(self.meta.title_sort, book['details']['sort_title'])

    def test_display_title_is_independent_of_sort(self):
        with io.open(self.book, 'r', encoding='utf-8') as f:
            book = json.load(f)
        details = book['details']
        details['subtitle'] = 'A guide to the city'
        details['series'] = [{'name': 'Walks', 'position': '2'}]
        for enabled, expected in [(False, 'A Short Walk'), (True, 'A Short Walk: A guide to the city (Walks 2)')]:
            self.prefs['compose_title'] = enabled
            with io.open(self.book, 'w', encoding='utf-8') as f:
                f.write(json.dumps(book, ensure_ascii=False))
            self.update('AudiobookAlbum')
            self.assertEqual(self.meta.title, expected)
            self.assertEqual(self.meta.title_sort, 'Short Walk')

    def test_missing_sort_title(self):
        with io.open(self.book, 'r', encoding='utf-8') as f:
            book = json.load(f)
        book['details']['sort_title'] = ''
        with io.open(self.book, 'w', encoding='utf-8') as f:
            f.write(json.dumps(book, ensure_ascii=False))
        self.update('AudiobookAlbum')
        self.assertEqual(self.meta.title, 'old')
        self.assertTrue(self.errors)

    def test_artist(self):
        with io.open(self.author, 'w', encoding='utf-8') as f:
            f.write(json.dumps(dict(version=1, name='Alex Stone', bio='Biografía', other_names=[], asin=''), ensure_ascii=False))
        with io.open(os.path.join(os.path.dirname(self.author), 'author.jpg'), 'wb') as f:
            f.write(b'photo')
        self.search('AudiobookArtist')
        self.assertTrue(self.results[0].id.startswith('abp-author-'))
        self.update('AudiobookArtist')
        self.assertEqual(self.meta.summary, 'Biografía')
        self.assertEqual(self.meta.title_sort, 'Alex Stone')
        self.prefs['sort_author_by_last_name'] = False
        with io.open(self.author, 'w', encoding='utf-8') as f:
            f.write(json.dumps(dict(version=1, name='Alex Stone', sort_name='Stone, Alex', bio='Bio'), ensure_ascii=False))
        self.update('AudiobookArtist')
        self.assertEqual(self.meta.title_sort, 'Stone, Alex')
        self.assertEqual(self.meta.posters['abp-author'], b'photo')

    def test_missing_and_broken(self):
        os.unlink(self.book)
        for kind in ['AudiobookArtist', 'AudiobookAlbum']:
            self.assertRaises(RuntimeError, self.search, kind)
            self.assertRaises(RuntimeError, self.update, kind)
            self.meta.id = 'abp-gone'
            self.update(kind)
            self.assertEqual(self.meta.title, 'old')
            self.meta.id = 'old'
        for path, kind in [(self.book, 'AudiobookAlbum'), (self.author, 'AudiobookArtist')]:
            with io.open(path, 'w', encoding='utf-8') as f:
                f.write('{')
            self.search(kind)
            self.update(kind)
            self.assertEqual(self.meta.title, 'old')
            self.assertIn(path, self.errors[-1])
        self.assertEqual(self.results, [])

    def test_tracks_and_invalid(self):
        path = os.path.join(self.folder, "Élan.m4b").encode("utf-8")
        self.media = Obj(all_parts=lambda: [Obj(file=path)])
        self.assertEqual(abp_book.folder_of(self.media), self.folder)
        path = os.path.join(self.folder, "Élan.m4b").encode("utf-8")
        self.media = Obj(tracks=[Obj(items=[Obj(parts=[Obj(file=path)])])])
        self.assertEqual(abp_book.folder_of(self.media), self.folder)
        with io.open(self.book, "w", encoding="utf-8") as f:
            f.write("{\"version\":1,\"id\":\"bad\"}")
        self.search("AudiobookAlbum")
        self.update("AudiobookAlbum")
        self.assertEqual(self.meta.title, "old")
        self.assertIn(self.book, self.errors[-1])

    def test_missing_local_id_search(self):
        os.unlink(self.book)
        self.media.id = "abp-gone"
        self.search("AudiobookAlbum")
        self.assertEqual(self.results, [])
        self.assertTrue(self.errors)

    def test_unsupported(self):
        with io.open(os.path.join(CODE, 'abp_book.py'), 'rb') as f:
            root = ast.parse(f.read())
        forbidden = set('open bytes any all sum next type getattr hasattr'.split())
        for node in ast.walk(root):
            if isinstance(node, ast.FunctionDef):
                self.assertFalse(node.name.startswith("_"), node.name)
            if isinstance(node, ast.Name):
                self.assertNotIn(node.id, forbidden)


if __name__ == '__main__':
    unittest.main()
