// Rode: node --test scripts/check-confirm-perigo.test.mjs
import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";
import { achar, verificar } from "./check-confirm-perigo.mjs";

test("achar: reprova o confirm destrutivo sem o 4.º argumento, pelo título ou pelo rótulo", () => {
  assert.deepEqual(achar('if (!(await confirm("Apagar x?", "Some.", "Apagar"))) return;').map((x) => x.linha), [1]);
  for (const v of ["Excluir", "Apagar", "Remover", "Revogar", "Descartar", "Inativar", "Desativar", "Estornar", "Desfazer"]) {
    assert.equal(achar(`await confirm("${v} o item?", "Texto.", "Confirmar");`).length, 1, `título ${v}`);
    assert.equal(achar(`await confirm("Tem certeza?", "Texto.", "${v}");`).length, 1, `rótulo ${v}`);
  }
  assert.equal(achar('await confirm("Cancelar a contagem?", "Texto.", "Cancelar contagem");').length, 1);
  assert.equal(achar('await confirm("Tem certeza?", "Texto.", "Cancelar contagem");').length, 1);
  assert.equal(achar('await confirm("Excluir x?", "Texto.", "Excluir", false);').length, 1);
  assert.equal(achar('await confirmar.confirm("Redefinir?", "Texto.", "Remover");').length, 1);
  assert.equal(achar('await confirm("Excluir x?", "Texto.");').length, 1); // sem rótulo, o título decide
});

test("achar: com perigo (true ou variável) passa", () => {
  assert.deepEqual(achar('await confirm("Apagar x?", "Some.", "Apagar", true);'), []);
  assert.deepEqual(achar('await confirm("Apagar x?", "Some.", "Apagar", perigo);'), []);
  assert.deepEqual(achar('await confirm("Apagar x?", "Some.", "Apagar", true,);'), []);
});

test("achar: decisão azul passa (Confirmar, Salvar, Emitir, Trocar, Adotar, Fechar, Aplicar) e o Cancelar puro é o botão de voltar", () => {
  for (const [t, r] of [["Confirmar?", "Confirmar"], ["Salvar?", "Salvar"], ["Emitir a nota?", "Emitir"], ["Trocar o modo da numeração?", "Trocar"],
    ["Adotar a nota da outra chave?", "Adotar"], ["Trocar o tipo do ajuste?", "Trocar e limpar"], ["Fechar a contagem?", "Fechar contagem"],
    ["Aplicar o reajuste?", "Aplicar"], ["Reabrir o período?", "Reabrir"], ["Gerar a venda agora?", "Gerar venda"]]) {
    assert.deepEqual(achar(`await confirm("${t}", "Texto.", "${r}");`), [], t);
  }
  assert.deepEqual(achar('await confirm("Voltar?", "Perde o que digitou.", "Cancelar");'), []);
});

test("achar: o verbo no meio do texto não conta, só o começo do título ou do rótulo", () => {
  assert.deepEqual(achar('await confirm("Sair e apagar os dados?", "Texto.", "Sair");'), []);
  assert.deepEqual(achar('await confirm("Gerar", "Vai excluir o rascunho.", "Gerar");'), []);
  assert.deepEqual(achar('await confirm("Conferi: não foi registrado", "Apagar nada.", "Conferi");'), []);
});

test("achar: texto em template, com ${…} e template dentro do ${…}", () => {
  assert.equal(achar("await confirm(`Excluir ${n} itens?`, `Texto ${a}.`, \"Excluir\");").length, 1);
  assert.equal(achar("await confirm(`Excluir ${n === 1 ? `o ${r}` : `${n} lançamentos`}?`, \"Não dá, (a, b).\", \"Excluir\");").length, 1);
  assert.deepEqual(achar("await confirm(`Excluir ${n === 1 ? `o ${r}` : `${n} lançamentos`}?`, \"Não dá, (a, b).\", \"Excluir\", true);"), []);
  assert.equal(achar("await confirm(`Cancelar o ${rotulo}?`, \"Texto.\", `Cancelar ${rotulo}`);").length, 1);
  assert.deepEqual(achar("await confirm(`Gerar o ${rotulo}?`, \"Texto.\", `Gerar ${rotulo}`);"), []);
  // `Cancelar` sozinho, mesmo em template, é o botão de voltar
  assert.deepEqual(achar("await confirm(`Voltar ${x}?`, \"Texto.\", `Cancelar`);"), []);
});

test("achar: chamada em várias linhas e com `true` na última", () => {
  const ruim = 'const ok = await confirm(\n  "Excluir x?",\n  `Texto, com vírgula ${a}.`,\n  "Excluir",\n);\nif (!ok) return;';
  assert.deepEqual(achar(ruim).map((x) => x.linha), [1]);
  assert.deepEqual(achar(ruim.replace('"Excluir",\n', '"Excluir",\n  true,\n')), []);
  assert.deepEqual(achar('if (!(await confirm("Excluir x?", "Texto.",\n  "Excluir", true))) return;'), []);
  // o título e o texto em variáveis: vale o rótulo
  assert.equal(achar('await confirm(\n  titulo,\n  texto,\n  "Excluir",\n);').length, 1);
  assert.deepEqual(achar('await confirm(titulo, texto, "Salvar");'), []);
});

test("achar: a vírgula dentro de ( ), [ ], { } e texto não separa argumentos", () => {
  assert.equal(achar('await confirm("Excluir x?", f(a, b), "Excluir");').length, 1);
  assert.deepEqual(achar('await confirm("Excluir x?", [a, b].join(", "), "Excluir", { a: 1 }.a);'), []);
  assert.equal(achar('await confirm("Excluir x?", { a: 1, b: 2 }.a, "Excluir");').length, 1);
});

test("achar: window.confirm, definições, tipos, comentários e textos não são a chamada", () => {
  assert.deepEqual(achar('if (window.confirm("Excluir x?")) {}'), []);
  assert.deepEqual(achar('function confirm(titulo: string, texto: string, rotulo: string, perigo?: boolean) {}'), []);
  assert.deepEqual(achar("type F = { confirm(titulo: string, texto: string, rotulo?: string): Promise<boolean> };"), []);
  assert.deepEqual(achar('// await confirm("Excluir x?", "Texto.", "Excluir");\nconst a = 1;'), []);
  assert.deepEqual(achar('/* await confirm("Excluir x?", "Texto.", "Excluir") */'), []);
  assert.deepEqual(achar('const s = "await confirm(\\"Excluir x?\\", \\"T\\", \\"Excluir\\")";'), []);
  assert.deepEqual(achar("const confirmado = confirmar(1);"), []);
  assert.deepEqual(achar("const { confirm } = useConfirm();"), []);
});

test("achar: `// perigo:ok <motivo>` na linha ou na de cima libera; sem motivo não", () => {
  assert.deepEqual(achar('// perigo:ok volta ao azul de propósito\nawait confirm("Excluir x?", "Texto.", "Excluir");'), []);
  assert.deepEqual(achar('await confirm("Excluir x?", "Texto.", "Excluir"); // perigo:ok é só um rascunho local'), []);
  assert.deepEqual(achar('{/* perigo:ok motivo */}\nawait confirm("Excluir x?", "Texto.", "Excluir");'), []);
  assert.equal(achar('// perigo:ok\nawait confirm("Excluir x?", "Texto.", "Excluir");').length, 1);
  assert.equal(achar('{/* perigo:ok */}\nawait confirm("Excluir x?", "Texto.", "Excluir");').length, 1);
  assert.equal(achar('// perigo:ok motivo\n\nawait confirm("Excluir x?", "Texto.", "Excluir");').length, 1); // 2 linhas acima não vale
});

test("achar: uma ocorrência por chamada, com a linha certa", () => {
  const a = achar('const x = 1;\nawait confirm("Excluir a?", "T.", "Excluir");\nawait confirm("Remover b?", "T.", "Remover");\nawait confirm("Salvar?", "T.", "Salvar");');
  assert.deepEqual(a.map((x) => x.linha), [2, 3]);
  assert.match(a[0].trecho, /Excluir a\?/);
});

test("verificar: varre apps/web/src, pula .test. e devolve arquivo:linha", () => {
  const raiz = mkdtempSync(join(tmpdir(), "perigo-"));
  const pasta = join(raiz, "apps", "web", "src", "pages");
  mkdirSync(pasta, { recursive: true });
  writeFileSync(join(pasta, "Boa.tsx"), 'await confirm("Excluir x?", "T.", "Excluir", true);\n');
  writeFileSync(join(pasta, "Ruim.tsx"), 'const a = 1;\nawait confirm("Excluir x?", "T.", "Excluir");\n');
  writeFileSync(join(pasta, "Ruim.test.tsx"), 'await confirm("Excluir x?", "T.", "Excluir");\n');
  const erros = verificar(raiz);
  assert.equal(erros.length, 1);
  assert.match(erros[0], /^apps\/web\/src\/pages\/Ruim\.tsx:2 /);
});
