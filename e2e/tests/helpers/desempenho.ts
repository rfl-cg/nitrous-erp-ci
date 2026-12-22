import type { CDPSession, Page } from "@playwright/test";

// Medição de desempenho em celular fraco (TEST-81): o estrangulamento de CPU e rede pelo CDP e a medição da rolagem moram aqui, para
// `mobile-desempenho.spec.ts` e `mobile-campo-desempenho.spec.ts` (ambos só rodam com E2E_PERF=1, então uma divergência não aparecia na CI).
// Os LIMITES (orçamentos) continuam em cada spec: são o contrato de cada tela, não do helper. A regra `desempenho` do corredor de roteiros
// (scripts/lib/roteiros/desempenho.mjs) reprova, fora daqui, o `Emulation.setCPUThrottlingRate` e o observador de `longtask` à mão.
// Para só medir, sem estrangular, o `newCDPSession` direto continua valendo (veja helpers/toque.ts); este helper é a medição, não o gesto.

/** CPU 4× mais lenta + rede de 1,6 Mbps de descida, 750 kbps de subida e 150 ms de latência (o «Slow 4G» / «Fast 3G» do Lighthouse: os mesmos números). Devolve a sessão, para `liberarDispositivo` e outros comandos CDP. */
export async function limitarDispositivo(page: Page): Promise<CDPSession> {
  const cdp = await page.context().newCDPSession(page);
  await cdp.send("Emulation.setCPUThrottlingRate", { rate: 4 });
  await cdp.send("Network.enable");
  await cdp.send("Network.emulateNetworkConditions", { offline: false, latency: 150, downloadThroughput: (1.6 * 1024 * 1024) / 8, uploadThroughput: (750 * 1024) / 8 });
  return cdp;
}

/** Tira a limitação de CPU e de rede de `limitarDispositivo`. */
export async function liberarDispositivo(cdp: CDPSession): Promise<void> {
  await cdp.send("Emulation.setCPUThrottlingRate", { rate: 1 });
  await cdp.send("Network.emulateNetworkConditions", { offline: false, latency: 0, downloadThroughput: -1, uploadThroughput: -1 });
}

/** O que `medirRolagem` devolve: `lentosPct` é a % de quadros acima de 50 ms; `maxQuadro` e `maxTarefaLonga` em ms; `linhasNoDom` só vem com `seletorLinhas`. */
export type MedidaRolagem = { quadros: number; lentosPct: number; maxQuadro: number; maxTarefaLonga: number; altura: number; linhasNoDom?: number };

/** Rola a página de ponta a ponta em passos (desce e sobe) e devolve quadros lentos e a maior tarefa longa. Com `seletorLinhas`, conta também os elementos que o casam no fim da rolagem (`linhasNoDom`). */
export async function medirRolagem(page: Page, { seletorLinhas }: { seletorLinhas?: string } = {}): Promise<MedidaRolagem> {
  return page.evaluate(async (seletor) => {
    const longas: number[] = [];
    const po = new PerformanceObserver((l) => l.getEntries().forEach((e) => longas.push(e.duration)));
    po.observe({ type: "longtask", buffered: false });
    const quadros: number[] = [];
    let ultimo = performance.now();
    let parar = false;
    const tick = (t: number) => { quadros.push(t - ultimo); ultimo = t; if (!parar) requestAnimationFrame(tick); };
    requestAnimationFrame(tick);
    const total = document.documentElement.scrollHeight - innerHeight;
    const passo = Math.max(60, innerHeight / 6);
    for (let y = 0; y < total; y += passo) {
      scrollTo(0, y);
      await new Promise((r) => setTimeout(r, 32));
    }
    for (let y = total; y > 0; y -= passo * 2) {
      scrollTo(0, y);
      await new Promise((r) => setTimeout(r, 32));
    }
    parar = true;
    po.disconnect();
    const lentos = quadros.slice(1).filter((d) => d > 50).length;
    const medida = { quadros: quadros.length - 1, lentosPct: quadros.length > 1 ? (100 * lentos) / (quadros.length - 1) : 0, maxQuadro: Math.max(0, ...quadros.slice(1)), maxTarefaLonga: Math.max(0, ...longas), altura: total + innerHeight };
    return seletor ? { ...medida, linhasNoDom: document.querySelectorAll(seletor).length } : medida;
  }, seletorLinhas);
}
