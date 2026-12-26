import assert from "node:assert/strict";
import test from "node:test";
import { apagar, areaLocal, consumir, consumirJson, disponivel, esvaziarSessao, gravar, gravarJson, ler, lerJson, MARCA_SUPORTE } from "../src/lib/armazenamento.ts";

// DUP-84: armazenamento do navegador num lugar só; nenhuma função lança.

/** Storage de mentira guardando texto, ou que lança em toda chamada (armazenamento bloqueado). */
function falso({ lanca = false } = {}) {
  const m = new Map();
  const talvez = () => { if (lanca) throw new DOMException("bloqueado", "SecurityError"); };
  return {
    getItem(k) { talvez(); return m.has(k) ? m.get(k) : null; },
    setItem(k, v) { talvez(); m.set(k, String(v)); },
    removeItem(k) { talvez(); m.delete(k); },
    _m: m,
  };
}
/** Troca localStorage e sessionStorage do globalThis (null = sem armazenamento nenhum, ReferenceError). */
function com(local, sessao, fn) {
  const orig = ["localStorage", "sessionStorage"].map((n) => [n, Object.getOwnPropertyDescriptor(globalThis, n)]);
  for (const [n, v] of [["localStorage", local], ["sessionStorage", sessao]]) {
    if (v === null) delete globalThis[n];
    else Object.defineProperty(globalThis, n, { configurable: true, value: v });
  }
  try { return fn(); } finally {
    for (const [n, d] of orig) { if (d) Object.defineProperty(globalThis, n, d); else delete globalThis[n]; }
  }
}
const ehLista = (v) => Array.isArray(v);

test("texto: grava, lê, consome e apaga na área certa", () => {
  const l = falso(), s = falso();
  com(l, s, () => {
    assert.equal(ler("local", "k"), null);
    assert.equal(gravar("local", "k", "1"), true);
    assert.equal(gravar("sessao", "k", "2"), true);
    assert.equal(l._m.get("k"), "1");
    assert.equal(s._m.get("k"), "2");
    assert.equal(ler("sessao", "k"), "2");
    assert.equal(consumir("sessao", "k"), "2");
    assert.equal(s._m.has("k"), false);
    assert.equal(consumir("sessao", "k"), null);
    assert.equal(apagar("local", "k"), true);
    assert.equal(l._m.has("k"), false);
    assert.equal(disponivel("local"), true);
    assert.equal(l._m.size, 0); // a chave de teste não fica
  });
});

test("JSON: mesmo formato de sempre (JSON.stringify do valor), validação e consumo único", () => {
  const l = falso(), s = falso();
  com(l, s, () => {
    assert.equal(gravarJson("local", "k", ["x"]), true);
    assert.equal(l._m.get("k"), '["x"]');
    assert.deepEqual(lerJson("local", "k", [], ehLista), ["x"]);
    l._m.set("antiga", '{"voz":"auto"}'); // o que as telas já guardavam
    assert.deepEqual(lerJson("local", "antiga", {}), { voz: "auto" });
    assert.deepEqual(lerJson("local", "antiga", [], ehLista), []); // outro formato: padrão
    assert.deepEqual(lerJson("local", "ausente", ["p"]), ["p"]);

    gravarJson("sessao", "c", { itens: [1] });
    assert.deepEqual(consumirJson("sessao", "c", undefined), { itens: [1] });
    assert.equal(s._m.has("c"), false);
    assert.equal(consumirJson("sessao", "c", "padrão"), "padrão");
  });
});

test("JSON corrompido ou «null» dão o padrão; consumir apaga mesmo assim", () => {
  const l = falso(), s = falso();
  com(l, s, () => {
    for (const ruim of ["{quebrado", "null", ""]) {
      l._m.set("k", ruim);
      assert.deepEqual(lerJson("local", "k", ["p"], ehLista), ["p"], ruim);
    }
    s._m.set("c", "{quebrado");
    assert.equal(consumirJson("sessao", "c", undefined), undefined);
    assert.equal(s._m.has("c"), false); // o lixo não volta na próxima tela
  });
});

test("armazenamento que lança em toda chamada: nada lança, leitura dá padrão e gravação devolve false", () => {
  com(falso({ lanca: true }), falso({ lanca: true }), () => {
    for (const area of ["local", "sessao"]) {
      assert.equal(ler(area, "k"), null);
      assert.equal(gravar(area, "k", "1"), false);
      assert.equal(apagar(area, "k"), false);
      assert.equal(consumir(area, "k"), null);
      assert.deepEqual(lerJson(area, "k", ["p"]), ["p"]);
      assert.equal(gravarJson(area, "k", { a: 1 }), false);
      assert.equal(consumirJson(area, "k", 7), 7);
      assert.equal(disponivel(area), false);
    }
  });
});

test("sem armazenamento nenhum (ReferenceError) também não lança", () => {
  com(null, null, () => {
    assert.equal(ler("local", "k"), null);
    assert.equal(gravar("sessao", "k", "1"), false);
    assert.equal(apagar("local", "k"), false);
    assert.deepEqual(lerJson("sessao", "k", []), []);
    assert.equal(consumirJson("sessao", "k", null), null);
    assert.equal(disponivel("local"), false);
  });
});

test("acessar o próprio objeto lança (SecurityError com cookies bloqueados): não lança", () => {
  const d = Object.getOwnPropertyDescriptor(globalThis, "sessionStorage");
  Object.defineProperty(globalThis, "sessionStorage", { configurable: true, get() { throw new DOMException("negado", "SecurityError"); } });
  try {
    assert.equal(ler("sessao", "k"), null);
    assert.equal(gravarJson("sessao", "k", 1), false);
    assert.equal(disponivel("sessao"), false);
  } finally {
    if (d) Object.defineProperty(globalThis, "sessionStorage", d); else delete globalThis.sessionStorage;
  }
});

test("aba de suporte (CD-17): o local do aparelho não muda; gravar e apagar valem só na memória da aba", () => {
  const l = falso(), s = falso();
  s.clear = () => s._m.clear();
  l._m.set("tema", "dark");
  l._m.set("meu", "de quem atende");
  s._m.set(MARCA_SUPORTE, "{}");
  com(l, s, () => {
    assert.equal(ler("local", "tema"), "dark"); // lê o que o aparelho já tinha
    assert.equal(gravar("local", "colunas-empresa", "x"), true);
    areaLocal().setItem("nitrous.preferencias-ui.admin", "{}");
    assert.equal(apagar("local", "meu"), true);
    assert.equal(ler("local", "colunas-empresa"), "x");
    assert.equal(ler("local", "meu"), null);
    assert.deepEqual([...l._m], [["tema", "dark"], ["meu", "de quem atende"]]);
    gravar("sessao", "voltar", "1");
    esvaziarSessao();
    assert.equal(s._m.size, 0);
    // sem a marca, o local volta a ser o do aparelho
    gravar("local", "depois", "1");
    assert.equal(l._m.get("depois"), "1");
  });
});
