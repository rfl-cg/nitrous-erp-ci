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
export async function assentar(page: Page) {
  for (let volta = 1; ; volta++) {
    try {
      return await page.evaluate(async () => {
        const finitas = document.getAnimations().filter((a) => a.effect?.getComputedTiming().endTime !== Infinity); // as infinitas (spinner, pulso) nunca acabam
        await Promise.all(finitas.map((a) => a.finished.catch(() => undefined)));
        await new Promise<void>((ok) => requestAnimationFrame(() => requestAnimationFrame(() => ok())));
      });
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
  await expect(page.locator('.pn-w[data-tipo="kpi_faturamento"] .pn-kpi-v')).toBeVisible({ timeout: 30_000 });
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
