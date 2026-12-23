import test from "node:test";
import assert from "node:assert/strict";
import { conferir, lerLista, normaliza, semComentarios, varrer } from "../../../scripts/em-breve.mjs";

test("acha «em breve» sem diferenciar maiúsculas, acentos nem espaços", () => {
  assert.equal(varrer("<p>Em   BREVE</p>").length, 1);
  assert.equal(varrer("<p>Emb reve</p>").length, 0);
  assert.equal(varrer("<p>Pronto</p>").length, 0);
});

test("classifica toast, texto e botão sem ação", () => {
  const a = varrer(['toast("Em breve: algo")', "<b>em breve</b>", "<button onClick={() => {}}>x</button>", "<button onClick={() => fazer()}>x</button>"].join("\n"));
  assert.deepEqual(a.map((x) => [x.linha, x.tipo]), [[1, "toast"], [2, "texto"], [3, "botao-sem-acao"]]);
});

test("ignora comentários", () => {
  assert.equal(varrer("// em breve\n/* em breve */\n * em breve").length, 0);
});

test("ocorrência fora da lista reprova; dentro passa; entrada sem uso vira obsoleta", () => {
  const { entradas, erros } = lerLista("# c\nA.tsx | Em breve: x | NOT-01\nB.tsx | sumiu | BOL-01\n");
  assert.equal(erros.length, 0);
  const r = conferir(
    [
      { arquivo: "A.tsx", linha: 1, tipo: "texto", trecho: "<p>em breve: x</p>" },
      { arquivo: "C.tsx", linha: 2, tipo: "texto", trecho: "<p>Em breve</p>" },
      { arquivo: "B2.tsx", linha: 3, tipo: "texto", trecho: "em breve: x" },
    ],
    entradas,
  );
  assert.deepEqual(r.fora.map((o) => o.arquivo), ["C.tsx", "B2.tsx"]);
  assert.deepEqual(r.obsoletas.map((e) => e.arquivo), ["B.tsx"]);
});

test("linha da lista sem item é erro", () => {
  assert.equal(lerLista("A.tsx | x").erros.length, 1);
  assert.equal(lerLista("A.tsx | x | ").erros.length, 1);
  assert.equal(normaliza("Ação  Já"), "acao ja");
});

test("manipuladores vazios em várias linhas, undefined e noop", () => {
  const a = varrer("<button\n  onClick={\n    () => {}\n  }\n/>\n<Switch onChange={() => undefined} />\n<X onSubmit={noop} />\n<Y onClick={() => fazer()} />");
  assert.deepEqual(a.map((x) => [x.linha, x.tipo]), [[2, "botao-sem-acao"], [6, "botao-sem-acao"], [7, "botao-sem-acao"]]);
});

test("helper emBreve(, toast «chega com o», flag de módulo e botão desabilitado", () => {
  const a = varrer(['emBreve(toast, "X", "Y")', "toast(`A chega na etapa 4`)", "{ label: 'A', emBreve: true }", '<button disabled title="Disponível em breve">x</button>', "function EmBreve() {"].join("\n"));
  assert.deepEqual(a.map((x) => x.tipo), ["helper", "helper", "flag-modulo", "desabilitado"]);
});

test("comentários de fim de linha e de bloco inline não contam", () => {
  assert.equal(varrer("const a = 1; // em breve\n{/* em breve */}<p>ok</p>\nconst b = /* em breve */ 2;").length, 0);
  assert.equal(semComentarios('<a href="http://x">em breve</a>').includes("em breve"), true);
});
