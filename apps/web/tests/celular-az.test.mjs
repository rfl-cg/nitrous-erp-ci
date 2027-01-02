import assert from "node:assert/strict";
import test from "node:test";
import { blocosAZ, fonteLocal, letraEm, trechoAZ } from "../src/ui/celular/az.ts"; // ".ts" explícito: o Node 24 carrega o TypeScript direto.

const nomes = (fonte) => fonte.letras.flatMap((l) => Array.from({ length: l.total }, () => l.letra)).map((_, i) => fonte.item(i));

test("ordem de agenda: sem acento nem maiúscula, «#» no fim, letra sem gente não aparece", () => {
  const fonte = fonteLocal(["zé da Feira", "Érica", "eduardo", "3 Irmãos", "Álvaro", "Ana", " bruno", "@Loja"], (n) => n);
  assert.deepEqual(fonte.letras, [{ letra: "A", total: 2 }, { letra: "B", total: 1 }, { letra: "E", total: 2 }, { letra: "Z", total: 1 }, { letra: "#", total: 2 }]);
  assert.deepEqual(nomes(fonte), ["Álvaro", "Ana", " bruno", "eduardo", "Érica", "zé da Feira", "@Loja", "3 Irmãos"]);
  assert.equal(fonte.item(8), undefined);
});

test("as posições saem só dos totais: saltar para uma letra não depende dos nomes", () => {
  const blocos = blocosAZ([{ letra: "A", total: 100 }, { letra: "B", total: 0 }, { letra: "M", total: 5000 }], 30, 60);
  assert.deepEqual(blocos.map((b) => [b.letra, b.inicio, b.topo, b.altura]), [["A", 0, 0, 6030], ["M", 100, 6030, 300030]]);
  assert.equal(letraEm(blocos, -10), "A");
  assert.equal(letraEm(blocos, 6029), "A");
  assert.equal(letraEm(blocos, 6030), "M");
  assert.equal(letraEm(blocos, 10 ** 9), "M");
  assert.equal(letraEm([], 0), "");
});

test("só o trecho à vista é desenhado, com folga", () => {
  const blocos = blocosAZ([{ letra: "A", total: 100 }, { letra: "M", total: 5000 }], 30, 60);
  const [m] = trechoAZ(blocos, 60_000, 60_600, 30, 60, 4);
  assert.equal(m.bloco.letra, "M");
  assert.equal(m.k1 - m.k0 <= 20, true);
  assert.equal(blocos[1].topo + 30 + m.k0 * 60 <= 60_000, true);
  assert.equal(blocos[1].topo + 30 + m.k1 * 60 >= 60_600, true);
  // na junção das letras, as duas
  assert.deepEqual(trechoAZ(blocos, 5900, 6200, 30, 60, 2).map((t) => t.bloco.letra), ["A", "M"]);
});

test("linhas medidas pelo conteúdo ajustam a altura do bloco e o espaço acima e abaixo", () => {
  const medidas = new Map([[0, 120], [1, 90], [2, 110]]);
  const blocos = blocosAZ([{ letra: "A", total: 2 }, { letra: "M", total: 3 }], 36, 60, medidas);
  // A: 36 + 120 + 90 = 246; M: 36 + 110 + 60 + 60 = 266
  assert.deepEqual(blocos.map((b) => [b.letra, b.topo, b.altura]), [["A", 0, 246], ["M", 246, 266]]);
  const [m] = trechoAZ(blocos, 392, 500, 36, 60, 0, medidas);
  assert.equal(m.bloco.letra, "M");
  assert.equal(m.k0, 1);
  assert.equal(m.k1, 3);
  assert.equal(m.acima, 110);
  assert.equal(m.abaixo, 0);
});
