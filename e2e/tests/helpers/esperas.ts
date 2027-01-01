import { expect, type Page } from "@playwright/test";

/**
 * Recarrega a página até `verifica` passar (trabalho em segundo plano, como importar anúncios ou pedidos de um canal,
 * só aparece na lista depois). A primeira tentativa é sem recarregar. `verifica` é uma asserção com `expect`, por exemplo
 * `() => expect(linha).toHaveCount(1, { timeout: 2000 })`: use um timeout curto nela, a repetição é do `toPass`.
 * `tentativas` (padrão 12) e `intervalo` (padrão 2500 ms) valem como nos laços antigos; o limite de tempo é
 * tentativas × (intervalo + 2500 ms), a folga cobre a recarga e a asserção de cada volta.
 */
export async function recarregarAte(page: Page, verifica: () => Promise<unknown>, opcoes: { tentativas?: number; intervalo?: number; aposRecarregar?: () => Promise<unknown> } = {}) {
  const { tentativas = 12, intervalo = 2500, aposRecarregar } = opcoes;
  let primeira = true;
  await expect(async () => {
    if (!primeira) {
      await page.reload();
      await aposRecarregar?.();
    }
    primeira = false;
    await verifica();
  }).toPass({ intervals: [intervalo], timeout: tentativas * (intervalo + 2500) });
}

/**
 * Espera a tela assentar: as animações e transições CSS em andamento terminam e passam dois quadros (a rolagem e os
 * `scroll`/`resize` já foram tratados). Vale para entrada de camada, captura de tela e dica que some ao rolar
 * (a dica do painel esconde no evento `scroll`, sem timer: dois quadros bastam).
 * Se a página recarregar no meio da espera (a recarga do `rede-retry.ts` quando o Chromium aborta um recurso com
 * `ERR_NETWORK_CHANGED`, ou a do app quando um chunk não baixa), espera o documento novo carregar e assenta nele.
 */
export async function assentar(page: Page, limiteMs = 15_000) {
  for (let volta = 1; ; volta++) {
    try {
      const presas = await page.evaluate(async (limite) => {
        const finita = (a: Animation) => a.effect?.getComputedTiming().endTime !== Infinity; // as infinitas (spinner, pulso) nunca acabam
        // só espera quem anda: animação pausada ou ociosa nunca termina sozinha (ex.: o pavio de um aviso com o mouse em cima)
        const finitas = document.getAnimations().filter((a) => a.playState === "running" && finita(a));
        const esperaFim = (ms: number) => new Promise<"limite">((ok) => window.setTimeout(() => ok("limite"), ms));
        const r = await Promise.race([Promise.all(finitas.map((a) => a.finished.catch(() => undefined))).then(() => "ok" as const), esperaFim(limite)]);
        if (r === "limite") {
          // não terminou no prazo: uma que ainda anda é defeito (diz quem é, em vez de pendurar o teste até o limite dele);
          // uma que parou no meio (pausou) não termina por si e não pesa
          const vivas = document.getAnimations().filter((a) => a.playState === "running" && finita(a));
          if (vivas.length) {
            return vivas.map((a) => {
              const alvo = (a.effect as KeyframeEffect | null)?.target as Element | null;
              const nome = (a as CSSAnimation).animationName ?? (a as CSSTransition).transitionProperty ?? "waapi";
              return `${nome} em <${alvo?.tagName?.toLowerCase() ?? "?"} class="${alvo?.className ?? ""}"> tempo=${a.currentTime}/${a.effect?.getComputedTiming().endTime}`;
            });
          }
        }
        // dois quadros; se a página não produzir quadro (nada a pintar), 1 s basta: sem animação em andamento a tela já está quieta
        await Promise.race([new Promise<void>((ok) => requestAnimationFrame(() => requestAnimationFrame(() => ok()))), esperaFim(1000)]);
        return [];
      }, limiteMs);
      if (presas.length) throw new Error(`assentar: a tela não assentou em ${limiteMs} ms, animação ainda em andamento:\n${presas.join("\n")}`);
      return;
    } catch (e) {
      // só a navegação no meio; 3 recargas seguidas já é defeito e o erro sobe
      if (volta > 3 || !String(e).includes("Execution context was destroyed")) throw e;
      await page.waitForLoadState("load");
    }
  }
}

/**
 * Espera as linhas e blocos «carregando» (esqueleto de tabela, `.skeleton`, esqueleto do painel) sumirem: a lista ou o bloco já mostra
 * o que veio do servidor. Substitui `waitForLoadState("networkidle")`, que dura enquanto houver 500 ms sem requisição e não diz o que a
 * tela mostra (TEST-35). `aria-busy` fica de fora de propósito: a faixa de implantação do painel o mantém ligado.
 */
export async function semEsqueleto(page: Page, timeout = 30_000) {
  await expect(page.locator(".skeleton, .skeleton-row, .pn-skel"), "ainda carregando (esqueleto na tela)").toHaveCount(0, { timeout });
}

/**
 * Espera o painel da página inicial estar de pé: o primeiro widget (faturamento) mostra o número e a tela assentou. Uma conta recém-criada
 * traz esse widget no layout padrão. O painel carrega sob demanda e sair antes de ele chegar (Vite frio) derruba a importação e vira erro
 * de página; por isso quem cadastra uma conta e segue por API espera por aqui (no lugar de `networkidle`, TEST-35).
 */
export async function painelPronto(page: Page) {
  // no celular o Início abre no dia (CEL-03); o painel com os indicadores fica em /painel
  await expect(page.locator('.pn-w[data-tipo="kpi_faturamento"] .pn-kpi-v, [data-testid="inicio-vendas-valor"]').first()).toBeVisible({ timeout: 30_000 });
  await assentar(page);
}

/** No toque, fechar a última folha dispara history.back() assíncrono. Antes de goto/reload,
 * espere a entrada da rota voltar, como em mobile-camadas, para o back não abortar a navegação. */
export async function esperarFechamentoDasFolhas(page: Page) {
  await expect.poll(() => page.evaluate(() => history.state?.nitrousLayer ?? null)).toBeNull();
}

/** Com folhas empilhadas, voltar pode revelar outra folha em vez da rota. */
export async function fecharFolha(page: Page, fechar: () => Promise<void>) {
  const folha = () => page.evaluate(() => (history.state?.nitrousLayer ?? null) as string | null);
  const aberta = await folha();
  await fechar();
  if (aberta) await expect.poll(folha).not.toBe(aberta);
}
