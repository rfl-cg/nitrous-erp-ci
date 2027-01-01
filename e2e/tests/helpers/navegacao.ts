import { expect, type Locator, type Page } from "@playwright/test";

/** A gaveta do menu (o toque): o `dialog` «Menu de navegação» que `menu-gaveta` abre. Os specs que conferem a gaveta usam esta busca (TEST-84). */
export function gavetaDoMenu(page: Page): Locator {
  return page.getByRole("dialog", { name: "Menu de navegação" });
}

// CEL-01: no celular não há gaveta nem botão no topo. O menu é o último lugar da barra de baixo e a conta fica no círculo dele.

/** A casca é a do celular? Quem decide é a largura (`html[data-ui]`), não o nome do perfil. */
export const ehCelular = (page: Page) => page.evaluate(() => document.documentElement.dataset.ui === "celular");

/**
 * Deita o celular e devolve a função que o põe em pé. Deitado, passa de 768 px e ganha o alto com o menu, a loja e a busca; em pé,
 * o cadastro em partes (CEL-04, CEL-09B) dá o pé ao «Salvar» e não tem esse alto. O celular pequeno deitado mede 740 px e
 * continuaria em modo celular: a largura é de pelo menos 844. O que foi digitado continua no formulário.
 */
export async function deitarCelular(page: Page) {
  const emPe = page.viewportSize()!;
  await page.setViewportSize({ width: Math.max(emPe.height, 844), height: emPe.width });
  await expect(page.locator("html")).toHaveAttribute("data-ui", "tablet");
  return async () => {
    await page.setViewportSize(emPe);
    await expect(page.locator("html")).toHaveAttribute("data-ui", "celular");
  };
}

/** A barra de baixo do celular. */
export const barraCelular = (page: Page) => page.getByRole("navigation", { name: "Principal" });

/** O botão que abre o menu no toque: «Menu» na barra do celular, o do topo no tablet. */
export const botaoDoMenu = (page: Page) => page.getByTestId("menu-gaveta").or(barraCelular(page).getByRole("button", { name: "Menu", exact: true }));

/** A conta no toque: a gaveta no tablet; no celular, Menu › círculo da pessoa. Os itens (`gaveta-sair`, `gaveta-celular`…) têm o mesmo `data-testid` nas duas. */
export async function abrirContaNoToque(page: Page) {
  // no celular a conta continua aberta depois que fecha a janela aberta por ela (senha, celular, grupo); o Menu, por baixo, fica inerte
  if (await page.getByTestId("conta-celular").count()) return;
  // no celular o «Menu» alterna: com ele já aberto, um segundo toque o fecharia
  if (!(await page.getByTestId("menu-celular").count())) await botaoDoMenu(page).click();
  if (await ehCelular(page)) await page.getByTestId("menu-conta").click();
}

/** O menu do toque aberto: a gaveta (tablet) ou a tela «Menu» (celular). */
export const menuDoToque = (page: Page) => page.getByTestId("menu-celular").or(gavetaDoMenu(page));

/** Abre o menu no toque e devolve o que abriu. */
export async function abrirMenuNoToque(page: Page) {
  await botaoDoMenu(page).tap();
  await expect(menuDoToque(page)).toBeVisible();
  return menuDoToque(page);
}

/** Com o menu aberto, entra num módulo e devolve onde ficam os links dele: o acordeão da gaveta ou a tela do módulo (no celular, volta antes da que estiver aberta). */
export async function entrarNoModulo(page: Page, id: string, nome: string): Promise<Locator> {
  if (await ehCelular(page)) {
    const tela = page.getByTestId("modulo-celular");
    if (await tela.count()) await tela.getByRole("button", { name: "Voltar" }).tap();
    await expect(tela).toHaveCount(0);
    // os módulos ficam na grade, e os links na lista do módulo: a barra de baixo pode ter lugares com os mesmos nomes
    await page.getByTestId("menu-modulos").getByRole("button", { name: nome, exact: true }).tap();
    return tela.getByRole("navigation", { name: nome });
  }
  await gavetaDoMenu(page).getByRole("button", { name: nome, exact: true }).tap();
  return gavetaDoMenu(page).locator(`#gv-subs-${id}`);
}

/** Fecha o menu do toque pelo Esc (no celular, a tela do módulo e depois o Menu). */
export async function fecharMenuNoToque(page: Page) {
  await page.keyboard.press("Escape");
  if (await ehCelular(page)) {
    await expect(page.getByTestId("modulo-celular")).toHaveCount(0);
    if (await page.getByTestId("menu-celular").count()) await page.keyboard.press("Escape");
  }
  await expect(menuDoToque(page)).toBeHidden();
}

/**
 * Navega pelo menu do perfil (dock no computador, gaveta no tablet, Menu no celular), sem recarregar a página.
 * `emTarefa`: num formulário do celular a barra dá lugar ao rodapé dele (CEL-01), e o caminho é a busca do alto.
 */
export async function irPara(page: Page, toque: boolean, modulo: string, sub: string, { emTarefa = false } = {}) {
  if (toque && (await ehCelular(page))) {
    if (emTarefa) {
      await expect(barraCelular(page)).toBeHidden();
      await page.getByTestId("busca-global").click();
      const busca = page.getByRole("dialog", { name: "Paleta de comandos" });
      await busca.getByLabel("Busca global").fill(sub);
      // a linha traz o nome da tela e, abaixo, o do módulo
      await busca.locator(".cmdk-list .it").filter({ hasText: new RegExp(`^${sub}`) }).first().click();
      return;
    }
    await botaoDoMenu(page).click();
    await page.getByTestId("menu-modulos").getByRole("button", { name: modulo, exact: true }).click();
    await page.getByTestId("modulo-celular").getByRole("navigation", { name: modulo }).getByRole("link", { name: sub, exact: true }).click();
  } else if (toque) {
    await page.getByTestId("menu-gaveta").click();
    const gaveta = gavetaDoMenu(page);
    await gaveta.getByRole("button", { name: modulo, exact: true }).click();
    await gaveta.getByRole("link", { name: sub, exact: true }).click();
  } else {
    await page.getByRole("button", { name: modulo, exact: true }).hover();
    await page.getByRole("menu", { name: modulo }).getByRole("menuitem", { name: sub, exact: true }).click();
  }
}

/** Sai da conta pelo menu da conta (computador), pela gaveta (tablet) ou pela conta do Menu (celular) e espera a tela de entrada. */
export async function sairDaConta(page: Page, toque: boolean) {
  if (!toque) {
    await page.getByTestId("menu-conta").click();
    await page.getByTestId("sair").click();
  } else {
    await abrirContaNoToque(page);
    // no celular o «Sair da conta» é a última linha, onde o aviso passageiro aparece: o toque iria para o aviso que ainda está entrando
    if (await ehCelular(page)) await expect(page.locator(".toast")).toHaveCount(0, { timeout: 15_000 });
    await page.getByTestId("gaveta-sair").click();
  }
  await expect(page).toHaveURL(/\/login/);
}

/** Abre a janela «Alterar senha» pelo menu da conta (computador), pela gaveta (tablet) ou pela conta do Menu (celular). */
export async function abrirTrocaDeSenha(page: Page, toque: boolean) {
  if (toque) {
    await abrirContaNoToque(page);
    await page.getByTestId("gaveta-trocar-senha").click();
  } else {
    await page.getByRole("button", { name: "Sua conta", exact: true }).click();
    await page.getByRole("button", { name: "Alterar senha", exact: true }).click();
  }
}

/** Abre o modal «Grupo econômico» (só para quem administra a empresa) pelo menu da conta (computador) ou pela gaveta (toque): a mesma autorização e o mesmo modal. */
export async function abrirGrupoEconomico(page: Page, toque: boolean) {
  if (toque) {
    await abrirContaNoToque(page);
    await page.getByTestId("gaveta-grupo-economico").click();
  } else {
    await page.getByTestId("menu-conta").click();
    await page.getByTestId("grupo-economico-abrir").click();
  }
  await expect(page.getByTestId("grupo-economico")).toBeVisible();
}

// ---------- Modo vendedor ----------
// No celular (CEL-01) o «Mais» e a barra antiga saíram: as telas de venda ficam no «Menu» da barra única, loja, tema e
// «Sair» na conta, e a faixa do pedido só existe com item. No tablet e no computador nada muda.

/** O «Mais» do Modo vendedor: a folha (tablet e computador) ou o «Menu» (celular). Devolve o que abriu. */
export async function abrirMaisDoCampo(page: Page): Promise<Locator> {
  await expect(page.getByTestId("campo-mais").or(barraCelular(page))).toBeVisible();
  if (await ehCelular(page)) return abrirMenuNoToque(page);
  await page.getByTestId("campo-mais").click();
  return page.getByRole("dialog", { name: "Mais" });
}

/** O que mostra que a barra do Modo vendedor está na tela: o «Mais» ou a barra do celular. */
export const barraDoCampo = (page: Page) => page.getByTestId("campo-mais").or(barraCelular(page));

/** Sai da conta por dentro do Modo vendedor. */
export async function sairDoCampo(page: Page) {
  if (await page.getByTestId("conta-celular").count()) return page.getByTestId("gaveta-sair").click(); // a conta já está aberta (saída cancelada)
  await expect(barraDoCampo(page)).toBeVisible();
  if (await ehCelular(page)) {
    await abrirContaNoToque(page);
    await page.getByTestId("gaveta-sair").click();
  } else {
    const mais = page.getByRole("dialog", { name: "Mais" });
    if (!(await mais.isVisible())) await page.getByTestId("campo-mais").click(); // com a saída cancelada, o «Mais» continua aberto
    await mais.getByRole("button", { name: "Sair" }).click();
  }
}

/** O número de pedidos na fila, na aba «Pedidos» (no celular, o selo do lugar «Pedidos» da barra). */
export const contadorDaFila = (page: Page) => page.getByTestId("campo-aba-contador").or(page.locator('.cs-base .cel-barra a[href="/campo/rascunhos"] .cel-selo'));

/** Um lugar da barra do Modo vendedor pelo endereço. */
export const abaDoCampo = (page: Page, endereco: string) => page.locator(`.cp-fbar a[href="${endereco}"], .cs-base .cel-barra a[href="${endereco}"]`);

/** Abre o pedido em andamento. No celular, no Catálogo, pelo carrinho do alto (a faixa só existe com item). */
export async function abrirPedidoDoCampo(page: Page) {
  if ((await ehCelular(page)) && new URL(page.url()).pathname === "/campo") await page.getByTestId("campo-topo-pedido").click();
  else await page.getByTestId("campo-barra-pedido").click();
}

/** Pedido vazio: a barra diz «Novo pedido»; no celular não há faixa de pedido. */
export async function esperarPedidoVazio(page: Page) {
  if (await ehCelular(page)) {
    await expect(barraCelular(page)).toBeVisible();
    await expect(page.getByTestId("campo-barra-pedido")).toHaveCount(0);
  } else await expect(page.getByTestId("campo-barra-pedido")).toContainText("Novo pedido");
}
