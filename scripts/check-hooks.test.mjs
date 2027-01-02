// Testa o scripts/check-hooks.mjs com trechos plantados (o ESLint de apps/web de verdade, sem tocar na árvore).
// Rode: node --test scripts/check-hooks.test.mjs (precisa do `pnpm install`).
import { test } from "node:test";
import assert from "node:assert/strict";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { avaliar, efeitoQueDevolve, lintar, semMotivo } from "./check-hooks.mjs";

const raiz = join(dirname(fileURLToPath(import.meta.url)), "..");
const ARQ = "apps/web/src/__plantado__.tsx";

async function conferir(codigo, teto = {}) {
  const resultados = await lintar(raiz, { textos: [{ caminho: ARQ, codigo }] });
  return avaliar(resultados, { raiz, teto, fontes: { [ARQ]: codigo } });
}

const IMPORTS = `import { useEffect, useState } from "react";\n`;

test("supressão com motivo passa; sem motivo ou sem regra reprova", () => {
  assert.deepEqual(semMotivo(`// eslint-disable-next-line react-hooks/exhaustive-deps -- só ao abrir`), []);
  assert.deepEqual(semMotivo(`}, [a]); // eslint-disable-line react-hooks/exhaustive-deps -- chave resume o escopo`), []);
  assert.deepEqual(semMotivo(`x(); /* eslint-disable-line react-hooks/exhaustive-deps -- só na montagem */ y();`), []);
  assert.equal(semMotivo(`// eslint-disable-next-line react-hooks/exhaustive-deps`).length, 1);
  assert.equal(semMotivo(`}, [a]); // eslint-disable-line react-hooks/exhaustive-deps --`).length, 1);
  assert.equal(semMotivo(`// eslint-disable-next-line react-hooks/exhaustive-deps -- ok`).length, 1, "motivo curto demais");
  assert.equal(semMotivo(`/* eslint-disable */`).length, 1, "arquivo inteiro sem regra nem motivo");
  assert.equal(semMotivo(`// eslint-disable-next-line -- sem regra nenhuma`).length, 1, "sem regra");
});

test("efeito que devolve rolagem, animação ou reprodução reprova; entre chaves passa", () => {
  assert.equal(efeitoQueDevolve(`useLayoutEffect(() => window.scrollTo(0, 0), []);`).length, 1);
  assert.equal(efeitoQueDevolve(`useEffect(() => caixa.current?.scrollIntoView({ block: "center" }), []);`).length, 1);
  assert.equal(efeitoQueDevolve(`\nuseEffect(\n  () => video.current?.play(),\n  []);`)[0].linha, 2);
  assert.deepEqual(efeitoQueDevolve(`useEffect(() => { window.scrollTo(0, 0); }, []);`), []);
  assert.deepEqual(efeitoQueDevolve(`useEffect(() => void window.scrollTo(0, 0), []);`), []);
  assert.deepEqual(efeitoQueDevolve(`useEffect(() => () => fala.current?.parar(), []);`), []);
  assert.deepEqual(efeitoQueDevolve(`// useEffect(() => window.scrollTo(0, 0), []);`), []);
});

test("o texto «eslint-disable» dentro de string não conta", () => {
  assert.deepEqual(semMotivo(`const dica = "// eslint-disable-next-line x";`), []);
});

test("código certo passa", async () => {
  const r = await conferir(`${IMPORTS}export function A({ id }: { id: string }) {
  const [v, setV] = useState("");
  useEffect(() => { setV(id); }, [id]);
  return <p>{v}</p>;
}
`);
  assert.deepEqual(r.erros, []);
  assert.equal(r.total, 0);
});

test("gancho plantado dentro de if reprova (rules-of-hooks)", async () => {
  const r = await conferir(`${IMPORTS}export function A({ ok }: { ok: boolean }) {
  if (ok) {
    const [v] = useState(1);
    return <p>{v}</p>;
  }
  return null;
}
`);
  assert.equal(r.erros.length, 1);
  assert.match(r.erros[0], /react-hooks\/rules-of-hooks/);
});

const FALTA_DEP = `${IMPORTS}export function A({ id }: { id: string }) {
  const [v, setV] = useState("");
  useEffect(() => { setV(id); }, []);
  return <p>{v}</p>;
}
`;

test("exhaustive-deps novo acima do teto reprova; dentro do teto passa", async () => {
  const fora = await conferir(FALTA_DEP);
  assert.equal(fora.erros.length, 1);
  assert.match(fora.erros[0], /fora do teto/);
  const acima = await conferir(FALTA_DEP.replace("}, []);", "}, []);\n  useEffect(() => { setV(id + 1); }, []);"), { [ARQ]: { max: 1, motivo: "x" } });
  assert.equal(acima.erros.length, 1);
  assert.match(acima.erros[0], /o teto é 1/);
  const dentro = await conferir(FALTA_DEP, { [ARQ]: { max: 1, motivo: "x" } });
  assert.deepEqual(dentro.erros, []);
  assert.equal(dentro.total, 1);
});

test("teto acima do uso avisa para baixar; arquivo sem aviso avisa para sair do teto", async () => {
  const abaixo = await conferir(FALTA_DEP, { [ARQ]: { max: 2, motivo: "x" } });
  assert.deepEqual(abaixo.erros, []);
  assert.match(abaixo.avisos[0], /baixe o teto/);
  const sumiu = await conferir(`${IMPORTS}export const n = 1;\n`, { [ARQ]: { max: 1, motivo: "x" } });
  assert.match(sumiu.avisos[0], /tire do teto/);
});

test("supressão com motivo libera; sem motivo reprova; sem necessidade reprova", async () => {
  const comMotivo = FALTA_DEP.replace("}, []);", "}, []); // eslint-disable-line react-hooks/exhaustive-deps -- só na montagem");
  assert.deepEqual((await conferir(comMotivo)).erros, []);

  const semM = await conferir(FALTA_DEP.replace("}, []);", "}, []); // eslint-disable-line react-hooks/exhaustive-deps"));
  assert.equal(semM.erros.length, 1);
  assert.match(semM.erros[0], /supressão sem motivo/);

  const inutil = await conferir(`${IMPORTS}export function A({ id }: { id: string }) {
  const [v, setV] = useState("");
  useEffect(() => { setV(id); }, [id]); // eslint-disable-line react-hooks/exhaustive-deps -- não precisa mais
  return <p>{v}</p>;
}
`);
  assert.equal(inutil.erros.length, 1);
  assert.match(inutil.erros[0], /Unused eslint-disable directive/);
});

test("supressão de regra que não roda reprova", async () => {
  const r = await conferir(`type B = Record<string, any>; // eslint-disable-line @typescript-eslint/no-explicit-any -- tipo solto da API\nexport type C = B;\n`);
  assert.equal(r.erros.length, 1);
  assert.match(r.erros[0], /no-explicit-any/);
});

// DUP-132: observação e relógio só pelos ganchos de lib/ (plantados, sem tocar na árvore).
import { avaliarObservacao, observacaoManual } from "./check-hooks.mjs";

test("IntersectionObserver e setInterval escritos à mão reprovam; comentário, texto e clearInterval não", () => {
  assert.equal(observacaoManual(`const io = new IntersectionObserver(() => {}, { rootMargin: "200px" });`).length, 1);
  assert.equal(observacaoManual(`const t = setInterval(() => x(), 1000);`).length, 1);
  assert.equal(observacaoManual(`const t = window.setInterval(() => x(), 1_000);`).length, 1);
  assert.deepEqual(observacaoManual(`// new IntersectionObserver(...) e setInterval( viraram gancho\nclearInterval(t);\nconst fraseDoTeste = typeof IntersectionObserver;`), []);
});

test("fora do teto reprova com o nome dos ganchos; dentro do teto passa; teto sobrando avisa", () => {
  const f = { "apps/web/src/pages/X.tsx": `useEffect(() => { const t = setInterval(f, 1000); return () => clearInterval(t); }, []);` };
  const fora = avaliarObservacao(f, {});
  assert.equal(fora.erros.length, 1);
  assert.match(fora.erros[0], /useAgora/);
  assert.deepEqual(avaliarObservacao(f, { "apps/web/src/pages/X.tsx": { max: 1, motivo: "outro tipo" } }).erros, []);
  assert.match(avaliarObservacao(f, { "apps/web/src/pages/X.tsx": { max: 2, motivo: "x" } }).avisos[0], /baixe o teto/);
  assert.match(avaliarObservacao({}, { "apps/web/src/pages/X.tsx": { max: 1, motivo: "x" } }).avisos[0], /tire do teto/);
});

test("os próprios ganchos de lib/ são isentos", () => {
  const f = {
    "apps/web/src/lib/agora.ts": `const t = setInterval(() => aplicar(Date.now()), ms);`,
    "apps/web/src/lib/secao-visivel.ts": `new IntersectionObserver(cb, {});`,
    "apps/web/src/lib/quando-perto.ts": `new IntersectionObserver(cb, {});`,
  };
  assert.deepEqual(avaliarObservacao(f, {}).erros, []);
});

test("a árvore real passa na guarda de observação (nada à mão fora do teto)", async () => {
  const { fontesDoWeb } = await import("./check-hooks.mjs");
  const { lerTeto } = await import("./lib/teto.mjs");
  const r = avaliarObservacao(fontesDoWeb(raiz), lerTeto(join(raiz, "scripts", "check-hooks.observacao.teto.json")));
  assert.deepEqual(r.erros, []);
  assert.deepEqual(r.avisos, []);
});

// QUAL-27: as formas que o DUP-132 deixava passar (plantadas, sem tocar na árvore).
test("new com cadeia (globalThis., window., parêntese opcional) reprova", () => {
  assert.equal(observacaoManual(`const io = new globalThis.IntersectionObserver(cb, {});`).length, 1);
  assert.equal(observacaoManual(`const io = new window.IntersectionObserver(cb, {});`).length, 1);
  assert.equal(observacaoManual(`const io = new (window.IntersectionObserver)(cb, {});`).length, 1);
  assert.equal(observacaoManual(`const io = new (globalThis.window.IntersectionObserver)(cb, {});`).length, 1);
});

test("Reflect.construct com IntersectionObserver reprova", () => {
  assert.equal(observacaoManual(`const io = Reflect.construct(IntersectionObserver, [cb, {}]);`).length, 1);
  assert.equal(observacaoManual(`const io = Reflect.construct(window.IntersectionObserver, [cb]);`).length, 1);
});

test("setInterval como valor (sem parênteses) reprova, inclusive com .call", () => {
  assert.equal(observacaoManual(`const rel = setInterval; rel(() => x(), 1000);`).length, 1);
  assert.equal(observacaoManual(`globalThis.setInterval.call(null, f, 1000);`).length, 1);
  assert.equal(observacaoManual(`const t = globalThis.setInterval;`).length, 1);
});

test("setInterval e IntersectionObserver entre aspas dentro de colchetes reprovam", () => {
  assert.equal(observacaoManual(`const t = globalThis["setInterval"](f, 1000);`).length, 1);
  assert.equal(observacaoManual(`const t = window['setInterval'](f, 1000);`).length, 1);
  assert.equal(observacaoManual(`const io = new globalThis["IntersectionObserver"](cb, {});`).length, 1);
});

test("tipos, typeof, instanceof, nomes parecidos e texto continuam passando", () => {
  const passa = [
    `if (typeof IntersectionObserver === "undefined") return;`,
    `const ok = x instanceof IntersectionObserver;`,
    `let io: IntersectionObserver | null = null;`,
    `const ref = useRef<IntersectionObserver>();`,
    `function f(e: IntersectionObserverEntry) {}`,
    `clearInterval(t);`,
    `const [intervalo, setIntervalo] = useState("30");`,
    `const msg = "use setInterval com cuidado";`,
    `const nome = "[\\"setInterval\\"]";`,
    `const t = new Date(); // new window.IntersectionObserver(…)`,
    `let t: ReturnType<typeof setInterval> | null = null;`,
    `const ref = useRef<ReturnType<typeof setInterval>>();`,
    `const nome = '["setInterval"]';`,
  ];
  for (const linha of passa) assert.deepEqual(observacaoManual(linha), [], linha);
});

test("QUAL-27 preserva tipos qualificados, texto multilinha e comentários", () => {
  const fonte = [
    "type T = ReturnType<typeof window.setInterval>;",
    "const texto = `exemplo:",
    "window['setInterval'] e new globalThis.IntersectionObserver(cb)`;",
    "Reflect.construct(Date, []); let io: IntersectionObserver;",
    "/* globalThis['IntersectionObserver'] */",
  ];
  assert.deepEqual(observacaoManual(fonte.join("\n")), []);
});

test("QUAL-27 identifica o alias no código e respeita os donos dos ganchos", () => {
  const fonte = "const t = globalThis['setInterval'];";
  assert.deepEqual(observacaoManual("// exemplo\n" + fonte), [{ linha: 2, trecho: fonte }]);
  assert.deepEqual(avaliarObservacao({
    "apps/web/src/lib/agora.ts": fonte,
    "apps/web/src/lib/secao-visivel.ts": "new window.IntersectionObserver(cb)",
    "apps/web/src/lib/quando-perto.ts": "Reflect.construct(globalThis.IntersectionObserver, [cb])",
  }, {}).erros, []);
});

test("QUAL-28 aponta a linha do new mesmo com quebra ou cast", () => {
  const fonte = [
    "// exemplo",
    "const a = new",
    "  IntersectionObserver(cb);",
    "const b = new window",
    "  .IntersectionObserver(cb);",
    "new (window as any).IntersectionObserver(cb);",
    "new (globalThis as typeof window).IntersectionObserver(cb);",
    '(globalThis as any)["setInterval"](f, 1000);',
  ];
  assert.deepEqual(observacaoManual(fonte.join("\n")),
    [2, 4, 6, 7, 8].map((linha) => ({ linha, trecho: fonte[linha - 1] })));
});

test("QUAL-28 não junta instruções nem confunde texto, tipos e outros construtores", () => {
  assert.deepEqual(observacaoManual(`
    new Date()
    IntersectionObserver.prototype;
    new window.Event("load");
    x instanceof IntersectionObserver;
    new C()
    typeof IntersectionObserver !== "undefined";
    new IntersectionObserverEntry();
    /* new
      IntersectionObserver(cb) */
    const texto = "new (window as any).IntersectionObserver(cb)";
    type T = ReturnType<typeof setInterval>;
  `), []);
});
