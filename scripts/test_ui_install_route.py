import importlib.util
from pathlib import Path
import unittest

ROOT = Path(__file__).resolve().parents[1]
spec = importlib.util.spec_from_file_location('install_route', ROOT/'deploy/bt/install-route.py')
route = importlib.util.module_from_spec(spec)
spec.loader.exec_module(route)


class InstallerRoute(unittest.TestCase):
    def test_only_known_site_block_and_mode_change(self):
        prefix = 'location = / { return 200; }\n'
        suffix = 'location ^~ /api/v1/ { proxy_pass http://127.0.0.1:9101; }\n'
        site = prefix+'# BEGIN one-time installer\nlocation = /install { deny all; }\n# END one-time installer\n'+suffix
        unit = '[Service]\nEnvironment=YK_INSTALL_DIR=/var/lib/ykgo/install\nEnvironment=YK_INSTALL_ACCESS=restricted-proxy\n'
        changed, config = route.plan(site, unit)
        self.assertTrue(changed.startswith(prefix) and changed.endswith(suffix))
        self.assertEqual(changed.count('include /opt/ykgo/deploy/nginx-install.conf;'), 1)
        self.assertEqual(config, unit.replace('restricted-proxy','bootstrap-token'))
        self.assertEqual(route.plan(changed,config),(changed,config))

    def test_unknown_or_duplicate_site_layout_is_rejected(self):
        unit='Environment=YK_INSTALL_ACCESS=restricted-proxy\n'
        for site in ('location / { return 403; }', 'include /opt/ykgo/deploy/nginx-install.conf;\n'*2):
            with self.assertRaises(ValueError): route.plan(site,unit)

    def test_unknown_service_mode_is_not_overwritten(self):
        with self.assertRaises(ValueError):
            route.plan('include /opt/ykgo/deploy/nginx-install.conf;','Environment=YK_INSTALL_ACCESS=custom\n')

    def test_single_installer_template_is_site_scoped(self):
        snippet=(ROOT/'deploy/bt/installer.conf.example').read_text()
        self.assertIn('location = /install {',snippet)
        self.assertIn('X-YK-Install-Access bootstrap-token;',snippet)
        self.assertIn('Authorization $http_authorization;',snippet)
        for name in ('locations.conf','web.conf.example'):
            self.assertIn('include /opt/ykgo/deploy/nginx-install.conf;', (ROOT/'deploy/bt'/name).read_text())


if __name__ == '__main__': unittest.main()
