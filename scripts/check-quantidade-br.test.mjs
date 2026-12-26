// Testa o scripts/check-quantidade-br.mjs com código sintético bom e ruim. Rode: node --test scripts/check-quantidade-br.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { spawnSync } from "node:child_process";
import { fileURLToPath } from "node:url";
import { analisar, analisarEdicao } from "./check-quantidade-br.mjs";

test("código bom passa: qtd(), conta, comparação, contagem inteira e comentário", () => {
  assert.deepEqual(analisar("<span>{qtd(it.quantidade)} {it.unidade}</span>"), []);
  assert.deepEqual(analisar("const n = Number(i.quantidade) * 2;"), []);
  assert.deepEqual(analisar("const aberta = Number(l.saldo) > 0;"), []);
  assert.deepEqual(analisar("const t = itens.reduce((a, i) => a + Number(i.quantidade), 0);"), []);
  assert.deepEqual(analisar("<small>{r.quantidade} boleto(s)</small>"), []);
  assert.deepEqual(analisar("// {Number(i.quantidade)}\nconst a = 1;"), []);
  assert.deepEqual(analisar("<b>{Number(i.valor)}</b>"), []);
});

test("Number(…quantidade) escrito na tela reprova, com a linha certa", () => {
  const a = analisar("const a = 1;\nreturn <span>{Number(it.quantidade)} un</span>;");
  assert.equal(a.length, 1);
  assert.equal(a[0].linha, 2);
  assert.equal(analisar("const t = `${Number(i.qtd)} un`;").length, 1);
  assert.equal(analisar("<b>{ Number( v.saldo ) }</b>").length, 1);
  assert.equal(analisar("<b>{Number(p.itens[0]?.quantidade)}</b>").length, 1, "índice e `?.` na expressão também");
});

test("String(Number(…)) e .toString() em volta também reprovam", () => {
  assert.equal(analisar("<b>{String(Number(i.quantidade))}</b>").length, 1);
  assert.equal(analisar("<b>{Number(i.saldo).toString()}</b>").length, 1);
  assert.equal(analisar("<b>{Number(i.quantidade).toFixed(2)}</b>").length, 1, "toFixed também escreve com ponto");
  assert.equal(analisar("<b>{Number(i.quantidade ?? 0)}</b>").length, 1, "com `?? 0`");
  assert.equal(analisar("`${Number(i.qtd || 0)} un`").length, 1, "com `|| 0`, em template");
  assert.deepEqual(analisar("<b>{Number(i.quantidade ?? 0) * 2}</b>"), [], "conta continua de fora");
  assert.deepEqual(analisar("<b>{Number(i.quantidade).toLocaleString(\"pt-BR\")}</b>"), [], "toLocaleString já sai em pt-BR");
});

const NOMES_NOVOS = ["vendido", "devolvido", "qtd_minima", "qtd_recebida", "qtd_esperada", "qtd_estoque", "disponivel", "reservado", "saldo_bip", "saldo_atual", "embalagem_quantidade"];

test("QUAL-53: cada nome decimal da lista fechada reprova no Number(…) e no campo cru", () => {
  for (const n of NOMES_NOVOS) {
    assert.equal(analisar(`<b>{Number(l.${n})}</b>`).length, 1, `Number(l.${n})`);
    assert.equal(analisar(`<b>{String(Number(l.${n}))}</b>`).length, 1, `String(Number(l.${n}))`);
    assert.equal(analisar(`<b>{l.${n}}</b>`).length, 1, `{l.${n}} cru`);
    assert.equal(analisar(`const t = \`\${l.${n}} un\`;`).length, 1, `\${l.${n}} cru em template`);
  }
  assert.equal(analisar("<b>{p.itens[0]?.vendido}</b>").length, 1, "índice e `?.` no campo cru");
  assert.equal(analisar("<b>{ r?.qtd_minima }</b>").length, 1, "`?.` direto e espaços");
  assert.equal(analisar("<b>{Number(i.disponivel ?? 0)}</b>").length, 1, "Number com `?? 0`");
  assert.equal(analisar("const a = 1;\nreturn <b>{l.reservado}</b>;")[0].linha, 2, "linha certa");
});

test("QUAL-53: campo cru com valor padrão, String(…) e .toString() também reprovam", () => {
  assert.equal(analisar("<td>{l.vendido ?? \"—\"}</td>").length, 1, "?? com texto");
  assert.equal(analisar("<td>{l.vendido || '—'}</td>").length, 1, "|| com texto");
  assert.equal(analisar("<td>{l.disponivel ?? 0}</td>").length, 1, "?? com número");
  assert.equal(analisar("<td>{String(l.vendido)}</td>").length, 1, "String(…)");
  assert.equal(analisar("<td>{l.vendido.toString()}</td>").length, 1, ".toString()");
  assert.deepEqual(analisar("<td>{l.qtd_vendas ?? \"—\"}</td>"), [], "contagem inteira com padrão segue livre");
  assert.deepEqual(analisar("<td>{l.vendido ?? fallback}</td>"), [], "padrão que não é literal fica de fora");
});

test("QUAL-53: contagem inteira, dinheiro e nomes parecidos NÃO reprovam", () => {
  for (const n of ["qtd_vendas", "qtd_devolucoes", "qtd_erros", "qtd_xml", "qtd_eventos", "vencidos_qtd", "vencem_30_qtd", "saldo_inicial", "saldo_final", "saldo_total", "saldo_anterior", "saldo_aberto", "saldo_data", "saldo_periodo", "saldo_previsto", "saldo_contas", "valor_minimo", "vendidos", "indisponivel"]) {
    assert.deepEqual(analisar(`<b>{Number(l.${n})}</b>`), [], `Number(l.${n})`);
    assert.deepEqual(analisar(`<b>{l.${n}}</b>`), [], `{l.${n}} cru`);
  }
});

test("QUAL-53: qtd(), conta, comparação, atributo e variável solta seguem livres", () => {
  assert.deepEqual(analisar("<b>{qtd(l.vendido)}</b>"), []);
  assert.deepEqual(analisar("<b>{qtd(l.qtd_minima)} un</b>"), []);
  assert.deepEqual(analisar("const f = Number(l.disponivel) > 0;"), []);
  assert.deepEqual(analisar("const t = itens.reduce((a, i) => a + Number(i.reservado), 0);"), []);
  assert.deepEqual(analisar("<b>{Number(l.vendido) * 2}</b>"), []);
  assert.deepEqual(analisar("<Input value={edit.qtd_minima} />"), [], "atributo de campo editável (value={x.nome}) não é texto de tela");
  assert.deepEqual(analisar("<Field error={erros.qtd_minima} />"), [], "mensagem de erro de campo não é quantidade");
  assert.deepEqual(analisar("<b>{disponivel}</b>"), [], "variável solta, sem ponto, não é campo da API");
  assert.deepEqual(analisar("<b>{o.disponivel ? \"sim\" : \"não\"}</b>"), [], "ternário com booleano não é o campo cru");
  assert.deepEqual(analisar("<b>{l.vendido.toFixed(2)}</b>"), [], "chamada na expressão fica de fora");
  assert.deepEqual(analisar("// {l.vendido}\nconst a = 1;"), [], "comentário");
});

test("QUAL-53: // quantidade-br:ok libera o campo cru e o novo Number(…); sem motivo, não", () => {
  assert.deepEqual(analisar("// quantidade-br:ok é contagem de caixas\n<b>{l.vendido}</b>"), []);
  assert.deepEqual(analisar("<b>{l.reservado}</b> // quantidade-br:ok contagem inteira"), []);
  assert.deepEqual(analisar("// quantidade-br:ok vai para o aria\n<i aria-valuenow={Number(l.disponivel)} />"), []);
  assert.equal(analisar("// quantidade-br:ok\n<b>{l.vendido}</b>").length, 1);
});

test("QUAL-53: o teto desce — nome novo na CLI reprova, passa com teto e pede para baixar quando some", () => {
  const aqui = dirname(fileURLToPath(import.meta.url));
  const raiz = mkdtempSync(join(tmpdir(), "qtd-br-nomes-"));
  mkdirSync(join(raiz, "scripts", "lib"), { recursive: true });
  mkdirSync(join(raiz, "apps", "web", "src", "pages"), { recursive: true });
  for (const f of ["check-quantidade-br.mjs", "lib/teto.mjs", "lib/varredor.mjs"]) writeFileSync(join(raiz, "scripts", f), readFileSync(join(aqui, f), "utf8"));
  const tela = join(raiz, "apps", "web", "src", "pages", "C.tsx");
  const teto = join(raiz, "scripts", "check-quantidade-br.teto.json");
  const rodar = () => spawnSync(process.execPath, [join(raiz, "scripts", "check-quantidade-br.mjs")], { encoding: "utf8" });
  writeFileSync(teto, "{}");
  writeFileSync(tela, "export const C = () => <b>{l.vendido}</b>;\n");
  const sem = rodar();
  assert.equal(sem.status, 1);
  assert.match(sem.stderr, /C\.tsx.*qtd\(\)/s);
  writeFileSync(teto, JSON.stringify({ "apps/web/src/pages/C.tsx": { max: 1, motivo: "teste" } }));
  assert.equal(rodar().status, 0);
  writeFileSync(tela, "export const C = () => <b>{qtd(l.vendido)}</b>;\n");
  const folga = rodar();
  assert.equal(folga.status, 0);
  assert.match(folga.stderr, /sumiu|sem quantidade|baixe|tire do teto/);
});

test("// quantidade-br:ok <motivo> na linha ou na de cima libera; sem motivo ou mais acima, não", () => {
  assert.deepEqual(analisar("// quantidade-br:ok vai para o aria-valuenow\n<i aria-valuenow={Number(i.quantidade)} />"), []);
  assert.deepEqual(analisar("<i data-q={Number(i.quantidade)} /> // quantidade-br:ok atributo de teste"), []);
  assert.equal(analisar("// quantidade-br:ok\n<b>{Number(i.quantidade)}</b>").length, 1);
  assert.equal(analisar("// quantidade-br:ok motivo\n\n<b>{Number(i.quantidade)}</b>").length, 1);
});

test("UX-63: qtd() abrindo campo editável reprova (value, defaultValue, useState, setX, chave de formulário)", () => {
  assert.equal(analisarEdicao("<Input value={qtd(l.qtd_minima)} />").length, 1);
  assert.equal(analisarEdicao("<input defaultValue={ qtd(l.fator) } />").length, 1);
  assert.equal(analisarEdicao("const [q, setQ] = useState(qtd(l.quantidade));").length, 1);
  assert.equal(analisarEdicao("const [q, setQ] = useState<string>(qtd(l.quantidade));").length, 1);
  assert.equal(analisarEdicao("setQ(qtd(l.disponivel));").length, 1);
  assert.equal(analisarEdicao("setEdit({ id: e.id, fator: qtd(e.fator) });").length, 1);
  assert.equal(analisarEdicao("setItens(d.itens.map((i) => ({ quantidade: qtd(i.quantidade) })));").length, 1);
  assert.equal(analisarEdicao("<Input value={numeroAte(n, 3)} />").length, 1, "numeroAte agrupa milhar igual");
  assert.equal(analisarEdicao("const a = 1;\nsetQ(inteiro(v));")[0].linha, 2);
});

test("UX-63: exibição, quantidadeEditavel, n2 e ternário de JSX seguem livres", () => {
  assert.deepEqual(analisarEdicao("<td>{qtd(l.quantidade)}</td>"), []);
  assert.deepEqual(analisarEdicao("<small>{i.contado === \"\" ? \"—\" : qtd(i.contado)}</small>"), []);
  assert.deepEqual(analisarEdicao("<Input value={quantidadeEditavel(l.qtd_minima)} />"), []);
  assert.deepEqual(analisarEdicao("setEdit({ fator: quantidadeEditavel(e.fator), preco: n2(e.preco) });"), []);
  assert.deepEqual(analisarEdicao("<Input value={brlCusto(loja?.custo)} readOnly />"), []);
  assert.deepEqual(analisarEdicao("// value={qtd(x)}\nconst a = 1;"), []);
  assert.deepEqual(analisarEdicao("<Input value={qtd(x)} readOnly /> // quantidade-br:ok campo só de leitura"), []);
  assert.deepEqual(analisarEdicao("// quantidade-br:ok só leitura\n<Input value={qtd(x)} readOnly />"), []);
  assert.deepEqual(analisarEdicao("x = qtd(v)", "apps/web/src/lib/numeros.ts"), []);
});

test("UX-63: a guarda inteira reprova no arquivo (CLI), com a mensagem de quantidadeEditavel", () => {
  const aqui = dirname(fileURLToPath(import.meta.url));
  const raiz = mkdtempSync(join(tmpdir(), "qtd-br-edicao-"));
  mkdirSync(join(raiz, "scripts", "lib"), { recursive: true });
  mkdirSync(join(raiz, "apps", "web", "src", "pages"), { recursive: true });
  for (const f of ["check-quantidade-br.mjs", "lib/teto.mjs", "lib/varredor.mjs"]) writeFileSync(join(raiz, "scripts", f), readFileSync(join(aqui, f), "utf8"));
  writeFileSync(join(raiz, "scripts", "check-quantidade-br.teto.json"), "{}");
  writeFileSync(join(raiz, "apps", "web", "src", "pages", "B.tsx"), "export const B = () => <Input value={qtd(l.qtd_minima)} />;\n");
  const r = spawnSync(process.execPath, [join(raiz, "scripts", "check-quantidade-br.mjs")], { encoding: "utf8" });
  assert.equal(r.status, 1);
  assert.match(r.stderr, /B\.tsx.*quantidadeEditavel/s);
});

test("o próprio lib/numeros.ts fica de fora", () => {
  assert.deepEqual(analisar("x = `${Number(v.quantidade)}`", "apps/web/src/lib/numeros.ts"), []);
});

test("o teto vale: ponto novo reprova, o do teto passa (a guarda roda na raiz do repositório)", () => {
  const aqui = dirname(fileURLToPath(import.meta.url));
  const raiz = mkdtempSync(join(tmpdir(), "qtd-br-"));
  mkdirSync(join(raiz, "scripts", "lib"), { recursive: true });
  mkdirSync(join(raiz, "apps", "web", "src", "pages"), { recursive: true });
  for (const f of ["check-quantidade-br.mjs", "lib/teto.mjs", "lib/varredor.mjs"]) writeFileSync(join(raiz, "scripts", f), readFileSync(join(aqui, f), "utf8"));
  writeFileSync(join(raiz, "apps", "web", "src", "pages", "A.tsx"), "export const A = () => <b>{Number(i.quantidade)}</b>;\n");
  const rodar = () => spawnSync(process.execPath, [join(raiz, "scripts", "check-quantidade-br.mjs")], { encoding: "utf8" });
  writeFileSync(join(raiz, "scripts", "check-quantidade-br.teto.json"), "{}");
  const sem = rodar();
  assert.equal(sem.status, 1);
  assert.match(sem.stderr, /A\.tsx.*qtd\(\)/s);
  writeFileSync(join(raiz, "scripts", "check-quantidade-br.teto.json"), JSON.stringify({ "apps/web/src/pages/A.tsx": { max: 1, motivo: "teste" } }));
  const com = rodar();
  assert.equal(com.status, 0, com.stderr);
  writeFileSync(join(raiz, "apps", "web", "src", "pages", "A.tsx"), "export const A = () => <b>{qtd(i.quantidade)}</b>;\n");
  const folga = rodar();
  assert.equal(folga.status, 0);
  assert.match(folga.stderr, /sumiu|sem quantidade|baixe|tire do teto/);
});
