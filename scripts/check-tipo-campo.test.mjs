import assert from "node:assert/strict";
import test from "node:test";
import { analisar } from "./check-tipo-campo.mjs";

const linhas = (src) => analisar(src).map((a) => a.linha);

test('pega type="number" cru em Input e em input, também com a marcação em várias linhas', () => {
  assert.deepEqual(linhas('a\n<Input type="number" min={1} />'), [2]);
  assert.deepEqual(linhas('<input className="x" type="number" value={v} onChange={(e) => set(e.target.value)} />'), [1]);
  assert.deepEqual(linhas('<Input\n  min={1}\n  type="number"\n  value={v}\n/>'), [1]);
  assert.deepEqual(linhas('<Input onChange={(e) => x(e)} type="number" />'), [1]);
});
test("pega e-mail e telefone sem kind", () => {
  assert.deepEqual(linhas('<Input type="email" value={e} />'), [1]);
  assert.deepEqual(linhas('x\n<input type="tel" value={t} />'), [2]);
});
test("não pega o que está certo: kind presente, outros tipos, InputInteiro e texto fora da marcação", () => {
  assert.deepEqual(linhas('<Input kind="email" type="email" value={e} />'), []);
  assert.deepEqual(linhas('<Input type="tel" kind="telefone" />'), []);
  assert.deepEqual(linhas('<Input kind="telefone" value={t} />'), []);
  assert.deepEqual(linhas('<Input type="date" /> <input type="time" /> <InputInteiro min={1} />'), []);
  assert.deepEqual(linhas('<Input value="type=\\"number\\"" />'), []);
  assert.deepEqual(linhas('<p>use type="number" aqui</p>'), []);
});
test("comentário não conta", () => {
  assert.deepEqual(linhas('// <Input type="number" />\n/* <input type="email" /> */\nconst x = 1;'), []);
  assert.deepEqual(linhas('{/* <Input type="number" /> */}'), []);
});
