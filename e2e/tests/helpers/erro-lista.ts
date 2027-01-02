import { expect, type Locator, type Page } from "@playwright/test";
import { assentar } from "./esperas";
import { falharLista } from "./falhar-rota";
import { conferirAlturaDeToque, verificaLayout, verificaNaTela } from "./layout";

/**
 * O que a tela deve mostrar quando a API falha (TD-ERRO-LISTAS, ROB-20; TEST-62): o alerta «Não foi possível carregar…» com
 * «Tentar de novo», nunca o vazio, e, depois de tentar de novo, o estado de verdade. Os 6 specs `mobile-erro-listas*` declaravam
 * o seu `type Caso` e escreviam este passo de novo; agora declaram só os dados e chamam `conferirErroDeLista`.
 */
export type CasoDeErro = {
  nome: string;
  url: string;
  api: RegExp;
  /** o que só aparece com a tela carregada: ausente enquanto há erro; visível depois do «Tentar de novo» */
  depois: (p: Page) => Locator;
  /** texto do alerta de erro (padrão: «Não foi possível carregar») */
  erro?: string;
  /** faixa pequena (opções/aviso), sem o motivo da API nem o cartão de vazio */
  faixa?: boolean;
  /** passo extra depois de abrir a tela (abrir a janela, o formulário…); recebe o toque */
  abrir?: (p: Page, toque: boolean) => Promise<void>;
  /** passo depois do «Tentar de novo», quando o `depois` mora dentro de uma folha (os filtros dos relatórios no celular) */
  abrirDepois?: (p: Page) => Promise<void>;
  /**
   * O que não pode estar na tela antes de tentar de novo. Padrão: `depois`. `false` não confere (a tela já mostra o que
   * `depois` acha, como a lista da NFC-e ao lado da faixa); uma função troca o alvo (o texto do «Nenhum…», não o `data-testid` dele).
   */
  ausente?: false | ((p: Page) => Locator);
  /** o vazio que nunca pode aparecer, nem antes nem depois do «Tentar de novo» (a lista tem dado) */
  vazio?: (p: Page) => Locator;
  /** `false`: o alerta não traz o motivo da API («Falha simulada»); o padrão é conferir, exceto na `faixa` */
  motivo?: false;
  /** Como confere o `depois` no fim: "unico" (visível, um só elemento), "primeiro" (o primeiro visível) ou "anexado" (só no DOM, como `<option>`). */
  confere?: "unico" | "primeiro" | "anexado";
  /**
   * A consulta tem `refetchInterval` e se atualizaria sozinha: o erro some em poucos segundos. O «Tentar de novo» é clicado logo que
   * o alerta aparece (só a altura do botão é medida antes), sem as conferências de layout nem de ausência (ROB-77).
   */
  atualizaSozinha?: true;
  /** o método da chamada que falha (padrão GET; UX-44: abrir a empresa no portal do contador é um POST) */
  metodo?: "POST";
};

export type OpcoesErroDeLista = {
  /** perfil de toque: o botão tem 44 px e a tela não estoura (`perfil(info).toque`; a lista do dia a dia usa `celular`) */
  toque: boolean;
  /** como conferir o `depois` quando o caso não diz (padrão: "unico") */
  confere?: CasoDeErro["confere"];
};

const alerta = (page: Page, texto: string) => page.getByRole("alert").filter({ hasText: texto });

async function conferirDepois(page: Page, c: CasoDeErro, padrao: CasoDeErro["confere"]) {
  const modo = c.confere ?? padrao ?? "unico";
  if (modo === "anexado") await expect(c.depois(page).first()).toBeAttached();
  else if (modo === "primeiro") await expect(c.depois(page).first()).toBeVisible();
  else await expect(c.depois(page)).toBeVisible();
}

/**
 * O passo inteiro de uma tela que falha: a 1.ª chamada devolve 500, a tela mostra o erro (e o motivo) sem o vazio, o botão
 * «Tentar de novo» tem 44 px no toque, tentar de novo chega à API e a tela cai no estado de verdade; conta 1 falha.
 * Um erro 500 com status não é repetido pelo query-client: só a 1.ª chamada falha.
 */
export async function conferirErroDeLista(page: Page, c: CasoDeErro, { toque, confere }: OpcoesErroDeLista) {
  const f = await falharLista(page, c.api, 1, "500", c.metodo);
  await page.goto(c.url);
  await c.abrir?.(page, toque);
  const erro = alerta(page, c.erro ?? "Não foi possível carregar");
  await expect(erro).toBeVisible();
  const tentar = erro.getByRole("button", { name: "Tentar novamente" });
  if (c.atualizaSozinha) {
    // sem passos entre o alerta e o clique: a próxima leitura automática (5 s) faria o alerta sumir antes
    if (toque) conferirAlturaDeToque((await tentar.boundingBox())?.height ?? 0);
  } else {
    if (!c.faixa && c.motivo !== false) await expect(erro).toContainText("Falha simulada");
    if (c.vazio) await expect(c.vazio(page)).toHaveCount(0);
    if (c.ausente !== false) await expect((c.ausente ?? c.depois)(page)).toHaveCount(0);
    await assentar(page); // janela ou gaveta ainda entrando mediria fora da tela
    await verificaNaTela(erro, `erro de ${c.nome}`);
    if (toque) {
      conferirAlturaDeToque((await tentar.boundingBox())?.height ?? 0);
      if (!c.abrir && !c.faixa) await verificaLayout(page, { conteudo: ".empty-state" });
    }
  }
  await tentar.click();
  await c.abrirDepois?.(page);
  await conferirDepois(page, c, confere);
  await expect(erro).toHaveCount(0);
  if (c.vazio) await expect(c.vazio(page)).toHaveCount(0);
  expect(f.falhas()).toBe(1);
  await f.parar();
  return { erro };
}

/**
 * Sem rede: o fetch aborta e o query-client repete uma vez, então a falha vale até parar. A tela mostra o motivo curto de
 * conexão, sem o vazio; ao voltar a rede, «Tentar de novo» recarrega. Não abre o passo extra do caso (`abrir`).
 */
export async function conferirErroSemRede(page: Page, c: CasoDeErro, { confere }: Pick<OpcoesErroDeLista, "confere"> = {}) {
  const f = await falharLista(page, c.api, 99, "rede");
  await page.goto(c.url);
  const erro = alerta(page, c.erro ?? "Não foi possível carregar");
  await expect(erro).toBeVisible();
  await expect(erro).toContainText("Sem conexão. Confira a internet e tente novamente.");
  if (c.ausente !== false) await expect((c.ausente ?? c.depois)(page)).toHaveCount(0);
  await f.parar();
  await erro.getByRole("button", { name: "Tentar novamente" }).click();
  await conferirDepois(page, c, confere);
  await expect(erro).toHaveCount(0);
  return { erro };
}
