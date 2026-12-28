import type { Locator, Page } from "@playwright/test";

// TEST-34: o gesto de dedo dos E2E (protocolo do navegador, `Input.dispatchTouchEvent`) mora aqui e só aqui.
// Eram seis cópias da sequência touchStart → vários touchMove → touchEnd, cada uma com as suas pausas e passos; o scripts/check-specs-helpers.mjs
// reprova `Input.dispatchTouchEvent` e `function centro` fora deste arquivo. Precisa de outro gesto? Passe o ponto, os passos ou a pausa como parâmetro.
// Para só *medir* (CDP sem tocar), o `newCDPSession` direto continua valendo: não entra aqui.

export type Ponto = { x: number; y: number };

/** Rola até o elemento e devolve o centro do `boundingBox`. */
export async function centro(l: Locator): Promise<Ponto> {
  await l.scrollIntoViewIfNeeded();
  const b = (await l.boundingBox())!;
  return { x: b.x + b.width / 2, y: b.y + b.height / 2 };
}

const ID = 1; // um dedo só, de id fixo: o mesmo toque que desce é o que sobe, cancela ou mexe depois

/**
 * Dedo de verdade: abre o CDP, desce em `ini` (`inicio`) e devolve os movimentos para o teste conduzir passo a passo.
 * Quem abre fecha: `fecha()` no fim (ou use `arrastar`, que fecha mesmo se o teste falhar).
 */
export async function dedo(page: Page, ini: Ponto) {
  const cdp = await page.context().newCDPSession(page);
  const envia = (type: "touchStart" | "touchMove" | "touchEnd" | "touchCancel", pontos: Ponto[]) =>
    cdp.send("Input.dispatchTouchEvent", { type, touchPoints: pontos.map((p) => ({ x: p.x, y: p.y, id: ID })) });
  let atual = 0;
  return {
    /** Põe o dedo no ponto de partida. */
    inicio: () => envia("touchStart", [ini]),
    /** Move o dedo para `ponto` (um touchMove só). */
    mover: (ponto: Ponto) => envia("touchMove", [ponto]),
    /** Desce até `dy` px (relativo ao ponto de partida), em `passos` movimentos (padrão 8). Vale a partir de onde o dedo parou. */
    desce: async (dy: number, passos = 8) => {
      const de = atual;
      for (let i = 1; i <= passos; i++) await envia("touchMove", [{ x: ini.x, y: ini.y + de + ((dy - de) * i) / passos }]);
      atual = dy;
    },
    /** Fim normal do gesto (`touchEnd`). */
    solta: () => envia("touchEnd", []),
    /** O navegador toma o gesto (vira `pointercancel`). */
    cancela: () => envia("touchCancel", []),
    /** Mexe o mesmo toque (mesmo id) depois do fim; o navegador pode ignorar, e o que importa é o campo não andar. */
    mexeDepois: (dy: number) => envia("touchMove", [{ x: ini.x, y: ini.y + dy }]).catch(() => undefined),
    /** Fecha a sessão do CDP. */
    fecha: () => cdp.detach(),
  };
}

/**
 * Mais de um dedo ao mesmo tempo: cada chamada diz onde está cada um, por id; o que sai do mapa é levantado e `{}`
 * levanta todos. Quem abre fecha (`fecha()`). Sair do `touchMove` não levanta o dedo no Chromium: levantar pede um
 * `touchEnd` com ele.
 */
export async function dedos(page: Page) {
  const cdp = await page.context().newCDPSession(page);
  const envia = (type: "touchStart" | "touchMove" | "touchEnd", onde: [string, Ponto][]) =>
    cdp.send("Input.dispatchTouchEvent", { type, touchPoints: onde.map(([id, p]) => ({ x: p.x, y: p.y, id: Number(id) })) });
  let naTela: Record<number, Ponto> = {};
  return {
    async na(onde: Record<number, Ponto>) {
      const saem = Object.entries(naTela).filter(([id]) => !(id in onde));
      const algumFica = Object.keys(naTela).length > saem.length;
      if (saem.length) await envia("touchEnd", saem);
      if (Object.keys(onde).length) await envia(algumFica ? "touchMove" : "touchStart", Object.entries(onde));
      naTela = onde;
    },
    fecha: () => cdp.detach(),
  };
}

/**
 * Gesto simples: põe o dedo em `de`, segura `seguraMs` (para gestos que esperam, como pintar horário), passa pelos pontos de `para`
 * (`passos` movimentos em linha reta, ou a lista de pontos dada) e solta. Fecha o CDP mesmo se o teste falhar no meio.
 */
export async function arrastar(page: Page, de: Ponto, para: Ponto | Ponto[], { passos = 12, seguraMs = 0 }: { passos?: number; seguraMs?: number } = {}) {
  const t = await dedo(page, de);
  try {
    await t.inicio();
    if (seguraMs) await page.waitForTimeout(seguraMs);
    const pontos = Array.isArray(para) ? para : Array.from({ length: passos }, (_, i) => ({ x: de.x + ((para.x - de.x) * (i + 1)) / passos, y: de.y + ((para.y - de.y) * (i + 1)) / passos }));
    for (const p of pontos) await t.mover(p);
    await t.solta();
  } finally {
    await t.fecha();
  }
}
