import assert from "node:assert/strict";
import test from "node:test";
import { abrirRetornoOAuth, consumirRetornoOAuth, ESPERA_DO_RETORNO_MS, guardarRetornoOAuth, haRetornoOAuth } from "../src/lib/retorno-oauth.ts";

// DUP-76: o retorno para /oauth/autorizar depois do login, num lugar só, sem quebrar com armazenamento bloqueado.

/** sessionStorage de mentira: um Map, ou que lança em tudo (armazenamento bloqueado). */
function comArmazenamento(armazenamento, fn) {
  const original = Object.getOwnPropertyDescriptor(globalThis, "sessionStorage");
  Object.defineProperty(globalThis, "sessionStorage", { configurable: true, value: armazenamento });
  try {
    return fn();
  } finally {
    if (original) Object.defineProperty(globalThis, "sessionStorage", original);
    else delete globalThis.sessionStorage;
  }
}

const mapa = () => {
  const m = new Map();
  return {
    getItem: (k) => (m.has(k) ? m.get(k) : null),
    setItem: (k, v) => m.set(k, String(v)),
    removeItem: (k) => m.delete(k),
    _m: m,
  };
};

const bloqueado = () => {
  const erro = () => {
    throw new DOMException("bloqueado", "SecurityError");
  };
  return { getItem: erro, setItem: erro, removeItem: erro };
};

test("guardar e consumir: devolve o caminho de autorização", () => {
  const s = mapa();
  comArmazenamento(s, () => {
    guardarRetornoOAuth("/oauth/autorizar?client_id=abc&state=1");
    assert.equal(consumirRetornoOAuth(), "/oauth/autorizar?client_id=abc&state=1");
  });
});

test("consumo único: a segunda leitura vem vazia e apagada", () => {
  const s = mapa();
  comArmazenamento(s, () => {
    guardarRetornoOAuth("/oauth/autorizar?x=1");
    assert.equal(haRetornoOAuth(), true);
    assert.equal(consumirRetornoOAuth(), "/oauth/autorizar?x=1");
    assert.equal(s._m.has("oauth-retorno"), false);
    assert.equal(haRetornoOAuth(), false);
    assert.equal(consumirRetornoOAuth(), null);
  });
});

test("recusa o que não começa com /oauth/autorizar? (e ainda assim apaga)", () => {
  for (const ruim of ["//outro.site", "/login", "/oauth/autorizar", "https://x.test/oauth/autorizar?a=1", " /oauth/autorizar?a=1", ""]) {
    const s = mapa();
    comArmazenamento(s, () => {
      guardarRetornoOAuth(ruim);
      assert.equal(consumirRetornoOAuth(), null, `deveria recusar ${JSON.stringify(ruim)}`);
      assert.equal(s._m.has("oauth-retorno"), false, "apaga mesmo quando recusa");
    });
  }
});

test("haRetornoOAuth: sem retorno ou com valor recusado, diz que não há", () => {
  const s = mapa();
  comArmazenamento(s, () => {
    assert.equal(haRetornoOAuth(), false);
    guardarRetornoOAuth("//outro.site");
    assert.equal(haRetornoOAuth(), false);
    assert.equal(s._m.has("oauth-retorno"), true, "haRetornoOAuth não apaga");
  });
});

test("sem sessionStorage (ambiente sem a API): não lança e segue o caminho normal", () => {
  // o node não tem sessionStorage: a ausência da global também cai no try
  assert.doesNotThrow(() => guardarRetornoOAuth("/oauth/autorizar?a=1"));
  assert.equal(consumirRetornoOAuth(), null);
  assert.equal(haRetornoOAuth(), false);
});

test("armazenamento que lança: nada lança, e o login segue (null / falso)", () => {
  comArmazenamento(bloqueado(), () => {
    assert.doesNotThrow(() => guardarRetornoOAuth("/oauth/autorizar?a=1"));
    assert.equal(consumirRetornoOAuth(), null);
    assert.equal(haRetornoOAuth(), false);
  });
});

test("armazenamento que lança só ao apagar: a leitura ainda vale", () => {
  const s = mapa();
  s.setItem("oauth-retorno", "/oauth/autorizar?a=1");
  s.removeItem = () => {
    throw new DOMException("bloqueado", "SecurityError");
  };
  comArmazenamento(s, () => {
    assert.equal(consumirRetornoOAuth(), "/oauth/autorizar?a=1");
  });
});

/** `window` de mentira que só anota para onde mandaram navegar. */
async function comJanela(fn) {
  const janela = Object.assign(new EventTarget(), { location: { destino: "", assign(u) { this.destino = u; } } });
  const original = Object.getOwnPropertyDescriptor(globalThis, "window");
  Object.defineProperty(globalThis, "window", { configurable: true, value: janela });
  try {
    await fn(janela);
  } finally {
    if (original) Object.defineProperty(globalThis, "window", original);
    else delete globalThis.window;
  }
}

const umaVolta = () => new Promise((ok) => setImmediate(ok));

test("ROB-141: abrir o retorno navega e só resolve quando o navegador restaura a tela («Voltar»)", () =>
  comJanela(async (janela) => {
    let resolveu = false;
    const espera = abrirRetornoOAuth("/oauth/autorizar?a=1").then(() => { resolveu = true; });
    await umaVolta();
    assert.equal(janela.location.destino, "/oauth/autorizar?a=1");
    assert.equal(resolveu, false, "enquanto a página nova não chega, quem chamou segue ocupado");
    janela.dispatchEvent(new Event("pageshow"));
    await espera;
    assert.equal(resolveu, true);
  }));

test("ROB-141: carga interrompida libera a tela no prazo e o retorno volta a ficar guardado", async (t) => {
  t.mock.timers.enable({ apis: ["setTimeout"] });
  const s = mapa();
  const original = Object.getOwnPropertyDescriptor(globalThis, "sessionStorage");
  Object.defineProperty(globalThis, "sessionStorage", { configurable: true, value: s });
  try {
    await comJanela(async (janela) => {
      let resolveu = false;
      const espera = abrirRetornoOAuth("/oauth/autorizar?a=1").then(() => { resolveu = true; });
      t.mock.timers.tick(ESPERA_DO_RETORNO_MS - 1);
      await umaVolta();
      assert.equal(resolveu, false, "antes do prazo segue ocupado");
      assert.equal(haRetornoOAuth(), false);
      t.mock.timers.tick(1);
      await espera;
      assert.equal(haRetornoOAuth(), true, "o próximo envio ainda leva à autorização");
      janela.dispatchEvent(new Event("pagehide"));
      assert.equal(haRetornoOAuth(), false, "a página nova só estava lenta: nada fica para uma próxima entrada");
    });
  } finally {
    if (original) Object.defineProperty(globalThis, "sessionStorage", original);
    else delete globalThis.sessionStorage;
  }
});
