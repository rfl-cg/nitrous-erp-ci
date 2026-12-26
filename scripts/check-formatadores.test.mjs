// Testa o scripts/check-formatadores.mjs com código sintético. Rode: node --test scripts/check-formatadores.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { analisar, verificar } from "./check-formatadores.mjs";

test("código bom passa: helpers, comentário e texto em minúsculas", () => {
  assert.deepEqual(analisar(`const a = fmtData(x); const b = numeroCasas(n, 2);`), []);
  assert.deepEqual(analisar(`// new Date(x).toLocaleDateString("pt-BR")\nconst a = 1;`), []);
  assert.deepEqual(analisar(`const t = nome.toLocaleLowerCase("pt-BR");`), []);
});

test("formatação escrita à mão reprova", () => {
  assert.equal(analisar(`new Date(x).toLocaleDateString("pt-BR")`).length, 1);
  assert.equal(analisar(`d.toLocaleTimeString("pt-BR", { hour: "2-digit" })`).length, 1);
  assert.equal(analisar(`v.toLocaleString("pt-BR", { maximumFractionDigits: 1 })`).length, 1);
  assert.equal(analisar(`const f = new Intl.NumberFormat("pt-BR");`).length, 1);
  assert.equal(analisar(`const f = new Intl.DateTimeFormat("pt-BR");`).length, 1);
});

test("toFixed(n).replace(...) à mão reprova (DUP-43); toFixed sozinho e numeroPlano passam", () => {
  assert.equal(analisar(`const t = total.toFixed(2).replace(".", ",");`).length, 1);
  assert.equal(analisar(`const t = (m / 1000).toFixed(1).replace(".", ",");`).length, 1);
  assert.equal(analisar(`const t = v.toFixed(casas).replace(".", ",");`).length, 1);
  assert.deepEqual(analisar(`const t = numeroPlano(total, 2); const p = x.toFixed(1);`), []);
});

test("DUP-171: tamanho de arquivo na conta à mão reprova; tamanhoArquivo, kbArquivo e toFixed de coordenada passam", () => {
  assert.equal(analisar("<td>{(a.tamanho / 1024).toFixed(0)} KB</td>").length, 1);
  assert.equal(analisar("const t = (bytes / (1 << 20)).toFixed(1);").length, 1);
  assert.equal(analisar("const t = (b / (1<<20) ).toFixed(2);").length, 1);
  assert.deepEqual(analisar("<td>{tamanhoArquivo(a.tamanho)}</td> {kbArquivo(n)}"), []);
  assert.deepEqual(analisar("const x = (p.x / 100).toFixed(1); const d = `M${(w / 2).toFixed(2)}`; const gb = (b / 1024 ** 3).toFixed(3);"), []);
});

test("DUP-171: lib/numeros.ts fica de fora; a conta à mão numa tela reprova", () => {
  const raiz = raizFalsa({
    "apps/web/src/lib/numeros.ts": "export const k = (b: number) => (b / 1024).toFixed(0);",
    "apps/web/src/ui/Anexos.tsx": "export const T = ({ a }) => <td>{(a.tamanho / 1024).toFixed(0)} KB</td>;",
  });
  const r = verificar(raiz, {});
  assert.equal(r.erros.length, 1);
  assert.match(r.erros[0], /ui\/Anexos\.tsx/);
});

test("DUP-42: conta de calendário à mão reprova; os helpers passam", () => {
  assert.equal(analisar("const i = (d) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, \"0\")}`;").length, 1);
  assert.equal(analisar(`return d.toISOString().slice(0, 10);`).length, 1);
  assert.equal(analisar(`return d.toISOString().substring(0,10);`).length, 1);
  assert.deepEqual(analisar(`const a = somaDias(h, 1); const b = dataLocal(new Date()); const t = d.toISOString();`), []);
});

test("DUP-69: data pura virada à mão e «há N min» à mão reprovam; fmtDiaISO, dataCurta e haTempo passam", () => {
  assert.equal(analisar(`const dia = (iso) => (iso ? iso.split("-").reverse().join("/") : "");`).length, 1);
  assert.equal(analisar(`x.slice(0, 10).split("-").reverse().join("/")`).length, 1);
  assert.equal(analisar(`d.split('-').reverse().slice(0, 2).join('/')`).length, 1);
  assert.equal(analisar(`d.dia.split("-").slice(1).reverse().join("/")`).length, 1);
  assert.equal(analisar(`const min = Math.max(0, Math.round((Date.now() - new Date(iso).getTime()) / 60000));`).length, 1);
  assert.equal(analisar(`const min = Math.floor((agora.getTime() - d.getTime()) / 60_000);`).length, 1);
  assert.equal(analisar("if (min < 60) return `há ${min} min`;").length, 1);
  assert.equal(analisar("return `há ${Math.round(min / 60)} h`;").length, 1);
  assert.deepEqual(analisar(`const a = fmtDiaISO(iso, "—"); const b = dataCurta(d); const c = haTempo(iso, { vazio: "nunca" });`), []);
  // Conta de outra coisa e «há N dias» vindo pronto do servidor não são o «há N min»; split/join sem reverse também passa.
  assert.deepEqual(analisar("const ms = Date.now() - inicio; const f = Math.round((new Date(iso).getTime() - Date.now()) / 60000);"), []);
  assert.deepEqual(analisar("const t = `última compra há ${c.dias} dias`; const p = cpf.split(\"-\").join(\"/\");"), []);
});

test("DUP-69: «dd/mm» com slice e data desmontada em texto reprovam; conta com .map(Number) passa", () => {
  assert.equal(analisar("const dc = (x) => `${x.slice(8, 10)}/${x.slice(5, 7)}`;").length, 1);
  assert.equal(analisar("t += `, até ${r.ate.slice(8, 10)}/${r.ate.slice(5, 7)}/${r.ate.slice(0, 4)}`;").length, 1);
  assert.equal(analisar("const b = (s) => `${s.slice(8)}/${s.slice(5, 7)}/${s.slice(0, 4)}`;").length, 1);
  assert.equal(analisar("{dias[i].data.slice(8)}/{dias[i].data.slice(5, 7)}").length, 1);
  assert.equal(analisar("<span>{o.data.slice(8, 10)}/{o.data.slice(5, 7)}</span>").length, 1);
  assert.equal(analisar(`const [a, m, d] = iso.split("-");`).length, 1);
  assert.equal(analisar(`const [a, m, d] = iso.slice(0, 10).split("-");`).length, 1);
  assert.equal(analisar(`const [, m, d] = x.split('-');`).length, 1);
  assert.deepEqual(analisar(`const [a, m, d] = iso.split("-").map(Number); const dia = Number(iso.slice(8, 10)); const mes = iso.slice(5, 7);`), []);
  assert.deepEqual(analisar("const p = `${a.slice(0, 4)}-${a.slice(4, 6)}`; const [ddd, num] = tel.split(\" \");"), []);
});

test("DUP-73b: primeira letra escrita à mão reprova; capitalizar e a inicial de uma letra passam", () => {
  assert.equal(analisar(`const r = s[0].toUpperCase() + s.slice(1);`).length, 1);
  assert.equal(analisar(`const r = w[0]?.toUpperCase() + w.slice(1);`).length, 1);
  assert.equal(analisar(`const r = s.charAt(0).toUpperCase() + s.slice(1);`).length, 1);
  assert.equal(analisar(`const r = s.replace(/^./, (c) => c.toUpperCase());`).length, 1);
  assert.equal(analisar(`const r = s.replace(/^./, c => c.toUpperCase());`).length, 1);
  assert.equal(analisar("const r = `${x[0].toUpperCase()}${x.slice(1)}`;").length, 1);
  assert.deepEqual(analisar(`const r = capitalizar(s); const i = d[0]!.toUpperCase(); const j = n.slice(0, 1).toUpperCase();`), []);
});

function raizFalsa(arquivos) {
  const raiz = mkdtempSync(join(tmpdir(), "formatadores-"));
  // QUAL-15: as duas pastas que a guarda varre existem sempre (vazias quando o teste não planta nada nelas)
  for (const pasta of ["apps/web/src", "apps/console/src"]) mkdirSync(join(raiz, pasta), { recursive: true });
  for (const [rel, fonte] of Object.entries(arquivos)) {
    const p = join(raiz, rel);
    mkdirSync(join(p, ".."), { recursive: true });
    writeFileSync(p, fonte);
  }
  return raiz;
}

test("ROB-29: célula de CSV escrita à mão reprova; celulaCsv/montarCsv/salvarCsv passam", () => {
  assert.equal(analisar("const csv = l.map((c) => `\"${String(c ?? \"\").replaceAll('\"', '\"\"')}\"`).join(\";\");").length, 1);
  assert.equal(analisar("const csv = c.map((v) => `\"${String(v).replace(/\"/g, '\"\"')}\"`);").length, 1);
  assert.equal(analisar("return '\"' + celula.replaceAll('\"', '\"\"') + '\"';").length, 1);
  assert.equal(analisar('const t = v.replaceAll("\\"", "\\"\\"");').length, 1);
  assert.deepEqual(analisar(`salvarCsv(linhas, "x.csv"); const b = blobCsv(l); const c = celulaCsv(v); const t = s.replaceAll('"', "'");`), []);
});

test("ROB-29: lib/csv.ts fica de fora; o trecho plantado numa tela reprova", () => {
  const raiz = raizFalsa({
    "apps/web/src/lib/csv.ts": "export const c = (v) => `\"${v.replaceAll('\"', '\"\"')}\"`;",
    "apps/web/src/pages/B.tsx": "export const c = (v) => `\"${v.replaceAll('\"', '\"\"')}\"`;",
  });
  const r = verificar(raiz, {});
  assert.equal(r.erros.length, 1);
  assert.match(r.erros[0], /pages\/B\.tsx/);
});

test("DUP-74: vírgula decimal à mão reprova (aspas duplas, simples e crase); virgula/numeroPlano e outros replace passam", () => {
  assert.equal(analisar(`const t = x.total.replace(".", ",");`).length, 1);
  assert.equal(analisar(`const t = String(n).replace('.', ',');`).length, 1);
  assert.equal(analisar("const t = v.replace(`.`, `,`);").length, 1);
  assert.equal(analisar(`<td>{a.aliquota.replace( ".",  "," )}%</td>`).length, 1);
  assert.equal(analisar(`const t = valorRef.replace(".", ",").replace("%", " %");`).length, 1);
  assert.deepEqual(analisar(`const t = virgula(x.total); const p = numeroPlano(v, 2); const a = decimalApi(s);`), []);
  // vírgula para ponto (rumo à API), troca de todos os pontos e regex ficam de fora
  assert.deepEqual(analisar(`const a = s.replace(",", "."); const b = s.replaceAll(".", ""); const c = s.replace(/\./g, "");`), []);
});

test("QUAL-12: vírgula decimal com regex e com replaceAll reprova (aspas simples, duplas e crase); milhar com regex passa", () => {
  assert.equal(analisar(`const t = String(n).replace(/\\./, ",");`).length, 1);
  assert.equal(analisar(`const t = x.total.replace(/\\./g, ",");`).length, 1);
  assert.equal(analisar("const t = x.replace(/[.]/g, `,`);").length, 1);
  assert.equal(analisar(`const t = x.replace( /\\./g ,  ',' );`).length, 1);
  assert.equal(analisar(`const t = s.replaceAll(".", ",");`).length, 1);
  assert.equal(analisar(`const t = s.replaceAll('.', ',');`).length, 1);
  assert.equal(analisar("const t = s.replaceAll(`.`, `,`);").length, 1);
  // milhar (segundo argumento vazio), troca de vírgula por ponto e regex de outra coisa ficam de fora
  assert.deepEqual(analisar(`const a = qtd.replace(/\\./g, ""); const b = s.replace(/\\./g, "").replace(",", ".");`), []);
  assert.deepEqual(analisar(`const a = s.replaceAll(".", ""); const b = s.replace(/ /g, ","); const c = s.replace(/\\./, "-");`), []);
  // regex dentro de comentário não conta
  assert.deepEqual(analisar(`// s.replace(/\\./, ",")\nconst a = 1;`), []);
});

test("QUAL-12: o trecho com regex plantado numa tela reprova; lib/numeros.ts fica de fora", () => {
  const raiz = raizFalsa({
    "apps/web/src/lib/numeros.ts": `export const virgula = (s) => s.replace(/\\./, ",");`,
    "apps/web/src/pages/E.tsx": `export const pct = (n) => String(n).replace(/\\./g, ",");`,
  });
  const r = verificar(raiz, {});
  assert.equal(r.erros.length, 1);
  assert.match(r.erros[0], /pages\/E\.tsx/);
});

test("DUP-74: o trecho plantado numa tela reprova; lib/numeros.ts fica de fora", () => {
  const raiz = raizFalsa({
    "apps/web/src/lib/numeros.ts": `export const virgula = (s) => s.replace(".", ",");`,
    "apps/web/src/pages/C.tsx": `export const pctTxt = (n) => String(n).replace(".", ",");`,
  });
  const r = verificar(raiz, {});
  assert.equal(r.erros.length, 1);
  assert.match(r.erros[0], /pages\/C\.tsx/);
});

test("DUP-87: arredondamento e centavos à mão reprovam (com parênteses aninhados e em JSX); arred, paraCentavos e o marcador passam", () => {
  assert.equal(analisar(`const r2 = (n: number) => Math.round(n * 100) / 100;`).length, 1);
  assert.equal(analisar(`const q3 = (n) => String(Math.round(n * 1000) / 1000);`).length, 1);
  assert.equal(analisar(`valor_unit: String(Math.round(v * 10000) / 10000)`).length, 1);
  assert.equal(analisar(`const sub = (l) => Math.max(0, Math.round((bruto(l) - descLinha(l)) * 100) / 100);`).length, 1);
  assert.equal(analisar(`const t = Math.round((a + (b ? f(c) || 0 : 0)) * 100)/100;`).length, 1);
  assert.equal(analisar(`const cent = (n) => Math.round(n * 100);`).length, 1);
  assert.equal(analisar(`<span>{brlCentavos(Math.round(Number(i.valor_venda) * 100))}</span>`).length, 1);
  assert.equal(analisar(`const x = Math.round(\n  (a - b) * 100,\n) / 100;`).length, 1);
  assert.deepEqual(analisar(`const a = arred(n); const b = arred(v, 4); const c = paraCentavos(n); const d = Math.round(z / 10_000);`), []);
  // outro fator, divisão por outro número e ms passam; o marcador num comentário libera o percentual, dentro de texto não
  assert.deepEqual(analisar(`const a = Math.round(x * 10) / 10; const b = Math.round(bmp.width * k); const c = Math.round(s * 1000);`), []);
  assert.deepEqual(analisar(`const pct = Math.round((a / b) * 100); // guarda-arred: % inteiro`), []);
  assert.deepEqual(analisar(`<i aria-valuenow={Math.round(p * 100) /* guarda-arred: barra de progresso */} />`), []);
  assert.equal(analisar(`const pct = Math.round(p * 100); const s = "guarda-arred: x";`).length, 1);
  assert.equal(analisar(`const pct = Math.round(p * 100); // guarda-arred:`).length, 1);
});

test("DUP-87: o trecho plantado numa tela reprova", () => {
  const raiz = raizFalsa({ "apps/web/src/pages/D.tsx": `export const r2 = (n: number) => Math.round(n * 100) / 100;` });
  const r = verificar(raiz, {});
  assert.equal(r.erros.length, 1);
  assert.match(r.erros[0], /pages\/D\.tsx/);
});

test("tela com toLocaleDateString reprova; os helpers e os testes ficam de fora", () => {
  const raiz = raizFalsa({
    "apps/web/src/lib/datas.ts": `export const f = (x) => x.toLocaleDateString("pt-BR");`,
    "apps/web/src/pages/A.test.tsx": `new Date().toLocaleDateString("pt-BR");`,
    "apps/web/src/pages/A.tsx": `export const q = (x) => new Date(x).toLocaleDateString("pt-BR");`,
  });
  const r = verificar(raiz, {});
  assert.equal(r.erros.length, 1);
  assert.match(r.erros[0], /pages\/A\.tsx/);
});

test("DUP-119: lista literal com os 7 dias da semana reprova, em qualquer forma", () => {
  // As oito listas que as telas tinham (domingo primeiro e segunda primeiro), como eram.
  assert.equal(analisar(`const DIA_SEMANA = ["domingo", "segunda", "terça", "quarta", "quinta", "sexta", "sábado"];`).length, 1);
  assert.equal(analisar(`export const DOW = ["dom", "seg", "ter", "qua", "qui", "sex", "sáb"];`).length, 1);
  assert.equal(analisar(`export const DOW_LONGO = ["domingo", "segunda-feira", "terça-feira", "quarta-feira", "quinta-feira", "sexta-feira", "sábado"];`).length, 1);
  assert.equal(analisar(`const DIAS = ["Dom", "Seg", "Ter", "Qua", "Qui", "Sex", "Sáb"];`).length, 1);
  assert.equal(analisar(`const NOMES = ['Domingo', 'Segunda', 'Terça', 'Quarta', 'Quinta', 'Sexta', 'Sábado'];`).length, 1);
  assert.equal(analisar(`const DIAS = ["Segunda-feira", "Terça-feira", "Quarta-feira", "Quinta-feira", "Sexta-feira", "Sábado", "Domingo"];`).length, 1);
  assert.equal(analisar(`const DIAS = [
  { n: 1, curto: "Seg", nome: "segunda" }, { n: 2, curto: "Ter", nome: "terça" }, { n: 3, curto: "Qua", nome: "quarta" }, { n: 4, curto: "Qui", nome: "quinta" },
  { n: 5, curto: "Sex", nome: "sexta" }, { n: 6, curto: "Sáb", nome: "sábado" }, { n: 7, curto: "Dom", nome: "domingo" },
];`).length, 1);
  const multi = analisar(`const x = 1;
const DIAS = [
  { value: "1", label: "Segunda-feira" },
  { value: "2", label: "Terça-feira" },
  { value: "3", label: "Quarta-feira" },
  { value: "4", label: "Quinta-feira" },
  { value: "5", label: "Sexta-feira" },
  { value: "6", label: "Sábado" },
  { value: "7", label: "Domingo" },
];`);
  assert.equal(multi.length, 1);
  assert.equal(multi[0].linha, 2); // aponta a linha do «[»
  // Sem acento e em maiúsculas também.
  assert.equal(analisar(`const D = ["DOM", "SEG", "TER", "QUA", "QUI", "SEX", "SAB"];`).length, 1);
});

test("DUP-119: lista literal com os 12 meses reprova; os derivados de lib/datas.ts e listas parciais passam", () => {
  assert.equal(analisar(`const M = ["janeiro", "fevereiro", "março", "abril", "maio", "junho", "julho", "agosto", "setembro", "outubro", "novembro", "dezembro"];`).length, 1);
  assert.equal(analisar(`const M = ["Jan", "Fev", "Mar", "Abr", "Mai", "Jun", "Jul", "Ago", "Set", "Out", "Nov", "Dez"];`).length, 1);
  assert.deepEqual(analisar(`const DIAS = NOMES_DIA_SEMANA_CURTO.map(capitalizar); const L = ORDEM_ISO.map((d) => comFeira(NOMES_DIA_SEMANA[d]));`), []);
  assert.deepEqual(analisar(`const MESES = NOMES_MES.map(capitalizar); const t = mesAno(2026, 2);`), []);
  // Os códigos do iCal e um mês solto não são a lista inteira. (QUAL-29: os dias úteis, 5 nomes, agora reprovam: ver o teste abaixo.)
  assert.deepEqual(analisar(`export const COD_DIA = ["SU", "MO", "TU", "WE", "TH", "FR", "SA"];`), []);
  assert.deepEqual(analisar(`const t = ["março", "abril"]; // ["dom", "seg", "ter", "qua", "qui", "sex", "sáb"]`), []);
});

test("QUAL-29: abreviação com ponto, trio de abreviações e nome de terça a domingo reprovam, com a dica de NOMES_DIA_SEMANA", () => {
  for (const c of [
    `const a = "sáb.";`, `const a = 'seg.';`, `const a = \`Dom.\`;`, `const a = "ter.";`,
    `const D = [ "Seg", "Ter", "Qua" ];`, `const D = ["seg.", "ter.", "qua."];`, `const D = ["Seg.", "Ter.", "Qua."];`, `const D = ["Seg", "Qua", "Sex"];`,
    `const D = "Seg, Ter, Qua";`, `const D = "seg,ter,qua,qui";`, `const D = "seg., ter., qua.";`, `const D = "Qui., Sex., Sáb.";`,
    `const D = ["terça", "quarta"];`, `const a = "Terça";`, `const a = "quarta-feira";`, `const a = "quinta";`, `const a = "Sexta";`,
    `const a = "sábado";`, `const a = "sabado";`, `const a = \`Domingo\`;`, `const a = "segunda-feira";`,
    `const UTEIS = ["segunda", "terça", "quarta", "quinta", "sexta"];`,
    `const a = v === "" ? "Terça" : "";`, `f("${"x".repeat(60)}", "Terça");`, `f("d'água", "Terça");`,
    `const DIAS = [{ value: "1", label: "Segunda" }, { value: "2", label: "Terça" }, { value: "3", label: "Quarta" }];`,
    `const DIAS = [{ value: "1", label: "seg." }, { value: "2", label: "ter." }, { value: "3", label: "qua." }];`,
  ]) {
    const a = analisar(c);
    assert.equal(a.length, 1, c);
    assert.match(a[0].dica, /NOMES_DIA_SEMANA \/ NOMES_DIA_SEMANA_CURTO/, c);
  }
  // linha certa nas listas em várias linhas (com e sem ponto)
  assert.equal(analisar(`const x = 1;\nconst D = [\n  "Seg",\n  "Ter",\n  "Qua",\n];`)[0].linha, 2);
  assert.equal(analisar(`const x = 1;\nconst D = [\n  "seg.",\n  "ter.",\n  "qua.",\n];`)[0].linha, 2);
});

test("QUAL-29: seg sem ponto, segunda sozinha, 2 dias, prosa, comentário, import e a definição do catálogo passam", () => {
  for (const c of [
    `<div className="seg" role="group">`, `<span className="seg">`, `const k = "seg";`, `const k = "segunda";`,
    `// ["Seg", "Ter", "Qua"]\nconst a = 1;`, `/* "sáb." e "terça" */ const a = 1;`,
    `const t = "Entrega de segunda a sexta";`, `const t = "Fechamos aos sábados e domingos";`, `const t = "Seg e Ter";`,
    `const D = ["Seg", "Ter"];`, `const D = ["seg", "seg", "seg"];`, `const D = ["Ter", "ter"];`,
    `const t = DIAS_SEMANA.map((d) => d.nome);`, `const D = NOMES_DIA_SEMANA_CURTO.map(capitalizar);`,
    `const D = [1, 2, 3, 4, 5, 6].map((d) => ({ value: String(d), label: capitalizar(NOMES_DIA_SEMANA[d]) }));`,
    `import { NOMES_DIA_SEMANA } from "../../lib/datas";`, `const t = "Quarta parte do pedido";`, `const t = "ter que pagar";`,
  ]) assert.deepEqual(analisar(c), [], c);
});

test("QUAL-29: copiar a tabela numa tela reprova e o catálogo lib/datas.ts continua de fora", () => {
  const raiz = raizFalsa({
    "apps/web/src/lib/datas.ts": `export const NOMES_DIA_SEMANA = ["domingo", "segunda", "terça", "quarta", "quinta", "sexta", "sábado"];\nexport const NOMES_DIA_SEMANA_CURTO = NOMES_DIA_SEMANA.map((n) => n.slice(0, 3));`,
    "apps/web/src/pages/Semana.tsx": `const DIAS = ["Seg", "Ter", "Qua"];`,
    "apps/web/src/pages/Botao.tsx": `export const B = () => <span className="seg">x</span>;`,
  });
  const r = verificar(raiz, {});
  assert.equal(r.erros.length, 1);
  assert.match(r.erros[0], /pages\/Semana\.tsx/);
  assert.match(r.erros[0], /NOMES_DIA_SEMANA_CURTO/);
});

test("DUP-119: lib/datas.ts fica de fora; a lista de dias plantada numa tela reprova", () => {
  const raiz = raizFalsa({
    "apps/web/src/lib/datas.ts": `export const NOMES_DIA_SEMANA = ["domingo", "segunda", "terça", "quarta", "quinta", "sexta", "sábado"];`,
    "apps/web/src/pages/Semana.tsx": `const DIAS = ["Dom", "Seg", "Ter", "Qua", "Qui", "Sex", "Sáb"];`,
  });
  const r = verificar(raiz, {});
  assert.equal(r.erros.length, 1);
  assert.match(r.erros[0], /pages\/Semana\.tsx/);
});

test("teto: dentro passa, acima reprova, abaixo avisa", () => {
  const raiz = raizFalsa({ "apps/web/src/A.tsx": `x.toLocaleString("pt-BR");` });
  const k = "apps/web/src/A.tsx";
  assert.equal(verificar(raiz, { [k]: { max: 1, motivo: "x" } }).erros.length, 0);
  assert.equal(verificar(raiz, { [k]: { max: 2, motivo: "x" } }).avisos.length, 1);
  assert.equal(verificar(raiz, { [k]: { max: 0, motivo: "x" } }).erros.length, 1);
});

test("DUP-73b: tela com primeira letra à mão reprova", () => {
  const raiz = raizFalsa({
    "apps/web/src/lib/datas.ts": `export const capitalizar = (s) => s.charAt(0).toUpperCase() + s.slice(1);`,
    "apps/web/src/pages/B.tsx": `export const t = (nome) => nome[0].toUpperCase() + nome.slice(1);`,
  });
  const r = verificar(raiz, {});
  assert.equal(r.erros.length, 1);
  assert.match(r.erros[0], /pages\/B\.tsx/);
});

test("o repositório está dentro do teto", () => {
  const r = verificar(join(import.meta.dirname, ".."));
  assert.deepEqual(r.erros, []);
});

test("QUAL-14: vírgula com regex e qualquer flag reprova (/\\./gu, /[.]/y, /\\./ug); milhar com essas flags passa", () => {
  assert.equal(analisar(`const t = x.replace(/\\./gu, ",");`).length, 1);
  assert.equal(analisar(`const t = x.replace(/\\./ug, ",");`).length, 1);
  assert.equal(analisar(`const t = x.replace(/[.]/y, ",");`).length, 1);
  assert.equal(analisar(`const t = x.replace(/[.]/dgimsuvy, ",");`).length, 1);
  assert.deepEqual(analisar(`const a = x.replace(/\\./gu, ""); const b = x.replace(/[.]/y, '');`), []);
});

test("QUAL-14: o marcador guarda-arred libera UM arredondamento da linha, não todos", () => {
  // duas contas de arredondamento na linha e um marcador: uma sobra e reprova
  assert.equal(analisar(`const a = Math.round(x * 100) / 100; const b = Math.round(p * 100); // guarda-arred: barra`).length, 1);
  // um arredondamento e um marcador: passa
  assert.deepEqual(analisar(`const b = Math.round(p * 100); // guarda-arred: barra`), []);
  // dois arredondamentos e um marcador (em comentário de bloco): o marcador libera um, o outro reprova
  assert.equal(analisar(`const a = Math.round(x * 100) / 100 + Math.round(p * 100) /* guarda-arred: % */ + 0;`).length, 1);
  assert.equal(analisar(`const a = Math.round(x * 100) / 100; const b = Math.round(y * 100); // guarda-arred: a e b`).length, 1);
});

test("QUAL-15: o console entra na guarda: formatação à mão em apps/console/src/telas reprova; o format.ts do console passa", () => {
  const raiz = raizFalsa({
    "apps/console/src/format.ts": `export const brl = (n) => "R$ " + new Intl.NumberFormat("pt-BR").format(n);`,
    "apps/console/src/telas/fiscal.tsx": "export const q = (t) => `${t.toFixed(1).replace(\".\", \",\")}%`;",
  });
  const r = verificar(raiz, {});
  assert.equal(r.erros.length, 1);
  assert.match(r.erros[0], /apps\/console\/src\/telas\/fiscal\.tsx/);
});

test("QUAL-15: «dd/mm» por concatenação com slice reprova (aspas duplas, simples e crase); diaCurto passa", () => {
  assert.equal(analisar(`const r = recentes.map((r) => r.em.slice(8, 10) + "/" + r.em.slice(5, 7));`).length, 1);
  assert.equal(analisar(`const d = (x) => x.slice(8) + '/' + x.slice(5, 7);`).length, 1);
  assert.equal(analisar("const d = (x) => x.em.slice(8, 10) + `/` + x.em.slice(5, 7);").length, 1);
  // data de outro jeito (ano, traço, ordem certa) e helper de dia não são o «dd/mm» à mão
  assert.deepEqual(analisar(`const a = x.slice(8, 10) + "-" + x.slice(5, 7); const b = x.slice(0, 4) + "/" + x.slice(5, 7);`), []);
  assert.deepEqual(analisar(`const rotulos = recentes.map((r) => diaCurto(r.em));`), []);
});

test("DUP-168: «se tem data, formata; senão traço» à mão reprova (com «—», \"\" e fuso); horaBR/diaHoraBR/dataHoraBR e fmtX sozinho passam", () => {
  assert.equal(analisar(`const hora = (iso?: string | null) => (iso ? fmtHora(iso) : "—");`).length, 1);
  assert.equal(analisar(`const hora = (iso?: string | null) => (iso ? fmtHora(iso, FUSO_BRASILIA) : "");`).length, 1);
  assert.equal(analisar(`const quando = (iso?: string) => (iso ? fmtDiaHora(iso) : "");`).length, 1);
  assert.equal(analisar(`const q = (iso) => (iso ? fmtDataHora(iso, FUSO_BRASILIA) : "—");`).length, 1);
  assert.equal(analisar(`const d = (iso) => (iso ? fmtData(iso) : '—');`).length, 1);
  assert.deepEqual(analisar(`const a = horaBR(iso); const b = diaHoraBR(iso, { vazio: "" }); const c = dataHoraBR(iso, { tz: FUSO_BRASILIA }); const d = fmtHora(iso);`), []);
  // «fmtDataHoraSeg» e a escolha entre dois formatos não são a moldura
  assert.deepEqual(analisar(`const a = ok ? fmtDataHoraSeg(x) : "—";`), []);
});

test("DUP-168: a moldura plantada numa tela reprova; lib/format.ts fica de fora", () => {
  const raiz = raizFalsa({
    "apps/web/src/lib/format.ts": `const ouVazio = (iso, f) => (iso ? fmtHora(iso) : "—");`,
    "apps/web/src/pages/H.tsx": `const hora = (iso) => (iso ? fmtHora(iso) : "—");`,
  });
  const r = verificar(raiz, {});
  assert.equal(r.erros.length, 1);
  assert.match(r.erros[0], /pages\/H\.tsx/);
});
