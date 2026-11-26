import unittest
from lig_runtime.web_cache import configure_assets


class WebCacheTests(unittest.TestCase):
    def test_hashed_assets_cached_html_not_cached(self):
        result = configure_assets('server {\n gzip_comp_level 9;\n    location / { try_files $uri /index.html; }\n}')
        self.assertIn('location ^~ /assets/', result)
        self.assertIn('location = /mcp', result)
        self.assertIn('"no-store" always', result)
        self.assertIn('gzip_comp_level 4;', result)

    def test_unknown_template_fails(self):
        with self.assertRaises(ValueError):
            configure_assets('not a server')
