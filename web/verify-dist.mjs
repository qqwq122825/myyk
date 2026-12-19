import { strict as assert } from 'node:assert';
import { lstatSync, readdirSync, readFileSync } from 'node:fs';

const assets = ['app.css', 'app.js', 'index.html'];
assert.deepEqual(readdirSync('dist').sort(), assets, 'Go web only serves these three files');
for (const name of assets) {
  const stat = lstatSync('dist/' + name);
  assert(stat.isFile() && stat.size > 0, 'empty or invalid asset: ' + name);
}
const html = readFileSync('dist/index.html', 'utf8');
assert(html.includes('src="/ykgo/app.js"') && html.includes('href="/ykgo/app.css"'));
assert(!html.includes('/src/'));
console.log('Verified /, /ykgo/app.js and /ykgo/app.css');
