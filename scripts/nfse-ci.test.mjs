import { readFileSync } from 'node:fs';
import assert from 'node:assert/strict';
import test from 'node:test';

test('CI repassa o emissor NFS-e simulado até a API do E2E', () => {
  const compose = readFileSync(new URL('../deploy/compose.dev.yml', import.meta.url), 'utf8');
  const ci = readFileSync(new URL('../.github/workflows/ci.yml', import.meta.url), 'utf8');
  assert.match(compose, /NITROUS_NFSE_SIMULADO: \$\{NITROUS_NFSE_SIMULADO:-\}/);
  const subirAPI = ci.slice(ci.indexOf('- name: Postgres, Mailpit e API')).split('- uses:')[0];
  assert.match(subirAPI, /NITROUS_NFSE_SIMULADO: "1"/);
});
