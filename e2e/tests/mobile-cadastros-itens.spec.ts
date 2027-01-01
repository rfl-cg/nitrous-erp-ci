import { expect, test } from "@playwright/test";
import { verificaAbasRolaveis, verificaLayout, verificaNaTela, aplicarTema } from "./helpers/layout";
import { cadastrarEmpresa, emailUnico, apiLogada } from "./helpers/empresa";
import { perfil } from "./helpers/perfil";
import { abrirParte, abrirParteDoItem } from "./helpers/cadastro";
import { TEMPO } from "./helpers/tempos";

test("cadastros e itens: listas em cartões, lote, formulários e auxiliares nos quatro perfis", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const touch = perfil(info).toque;
  const celular = perfil(info).celular;
  const minimo = 44; // a medição só roda no toque: no computador há animações infinitas que travam o `getAnimations`
  const email = emailUnico("m10", info);
  await cadastrarEmpresa(page, "Cadastros M10", email, { nome: "Admin M10" });
  const { cabecalho: headers, post } = await apiLogada(page.request, email);
  await post("/clientes", { tipo_pessoa: "PF", nome: "Cliente M10" });
  await post("/clientes", { tipo_pessoa: "PF", nome: "Cliente M10 B" });
  const fornecedorM10 = await post("/fornecedores", { tipo_pessoa: "PJ", nome: "Fornecedor M10" });
  await post("/transportadoras", { tipo_pessoa: "PJ", nome: "Transportadora M10" });
  const lojas = await (await page.request.get("/v1/lojas", { headers })).json();
  const produtoM10 = await post("/produtos", {
    nome: "Produto M10",
    custo: "10,00",
    lojas: [{ loja_id: lojas[0].id, atual: "8" }],
    fornecedores: [{ fornecedor_id: fornecedorM10.id, codigo_no_fornecedor: "FORN-M10-000123" }],
  });
  await post("/servicos", { nome: "Servico M10", lojas: [{ loja_id: lojas[0].id }] });

  const telas: [string, string][] = [
    ["/cadastros/clientes", "Cliente M10"],
    ["/cadastros/fornecedores", "Fornecedor M10"],
    ["/cadastros/transportadoras", "Transportadora M10"],
    ["/itens/produtos", "Produto M10"],
    ["/itens/servicos", "Servico M10"],
  ];
  for (const [rota, nome] of telas) {
    await page.goto(rota);
    await expect(page.getByText(nome, { exact: true }).first()).toBeVisible();
    if (celular) {
      // CEL-04: no celular os cadastros são a lista de agenda; CEL-09A: produtos abrem por grupo; serviços seguem em cartões
      if (rota === "/itens/produtos") await expect(page.getByTestId("produto-grupo-item").first()).toBeVisible();
      else await expect(rota.startsWith("/cadastros/") ? page.getByTestId("lista-celular").locator(".cel-linha").first() : page.locator(".lista-cartao").first()).toBeVisible();
    }
    if (touch) await verificaLayout(page, { minimo, navegacao: ".top, .gv, .lista-cartao .row-act .icon-btn, .lista-cartao input, .cs-barra a, .cs-barra button" });
    for (const theme of ["light", "dark"]) {
      await aplicarTema(page, theme);
      await page.screenshot({ path: info.outputPath(`${rota.replaceAll("/", "-")}-${theme}.png`), fullPage: true });
    }
  }

  // lote por toque nas linhas (celular) ou na barra de sempre (computador e tablet)
  await page.goto("/cadastros/clientes");
  if (celular) {
    // M-09 e CEL-04: no celular «Mais ações» do cabeçalho reúne as ações secundárias, com «Importar» e «Selecionar»
    await page.getByRole("button", { name: "Mais ações", exact: true }).click();
    await expect(page.getByText("Exportar Excel (.xlsx)", { exact: true })).toBeVisible();
    await expect(page.getByRole("button", { name: "Importar", exact: true })).toBeVisible();
    await page.getByRole("button", { name: "Selecionar", exact: true }).click();
    await page.getByTestId("lista-celular").getByRole("checkbox").first().check();
    await expect(page.getByRole("heading", { name: "1 selecionado" })).toBeVisible();
    if (touch) await verificaLayout(page, { minimo });
    await page.getByTestId("rodape-tarefa").getByRole("button", { name: "Ações dos selecionados" }).click();
    await expect(page.getByRole("button", { name: "Inativar", exact: true })).toBeVisible();
    await page.keyboard.press("Escape");
  } else {
    await expect(page.locator("tbody tr")).toHaveCount(2);
    const primeiraLinha = page.locator("tbody tr").first().getByRole("checkbox");
    await expect(primeiraLinha).toBeEnabled();
    await primeiraLinha.check();
    await expect(page).toHaveURL(/\/cadastros\/clientes$/);
    await expect(primeiraLinha).toBeChecked();
    await expect(page.getByRole("toolbar", { name: "Ações em massa" })).toContainText("1 selecionado");
  }

  // M-09: produtos no celular mostram "Ajustar preços em massa" no "Mais" do cabeçalho
  if (celular) {
    await page.goto("/itens/produtos");
    await page.getByRole("button", { name: "Mais", exact: true }).click();
    await expect(page.getByText("Ajustar preços em massa", { exact: true })).toBeVisible();
    await page.keyboard.press("Escape");
  }

  // G-01 e CEL-09B: etiquetas em linhas de produto no celular (cartões no tablet), com preço e estoque à vista; abas com aviso de rolagem
  await page.goto("/itens/etiquetas");
  await expect(page.getByText("Produto M10").first()).toBeVisible();
  if (celular) {
    await expect(page.getByRole("list", { name: "Gerar etiquetas" }).locator(".lp").first()).toBeVisible();
    for (const rotulo of ["Preço", "Estoque"]) await verificaNaTela(page.locator(".pr-lista .lp-col", { hasText: rotulo }).first(), `${rotulo} da etiqueta`);
  } else if (touch) await verificaNaTela(page.getByRole("columnheader", { name: "Valor" }), "Valor da etiqueta");
  if (touch) await verificaAbasRolaveis(page);

  // G-01: tabelas de preço e de estoque por loja do produto mostram o valor no celular
  if (celular) {
    await page.goto(`/itens/produtos/${produtoM10.id}/editar`);
    await abrirParteDoItem(page, "Preços"); // CEL-09B: no celular o cadastro é em partes
    await expect(page.getByTestId("custo-final")).toBeVisible();
    await verificaNaTela(page.locator('table.precos td[data-label="Preço de venda"] input').first(), "Preço de venda");
    await abrirParteDoItem(page, "Estoque");
    await verificaNaTela(page.locator('td[data-label="Mínimo"] input').first(), "Estoque mínimo");
  }

  // G-08: a linha do fornecedor (com o código) cabe no cartão, sem rolagem lateral
  let conferiu = false;
  const conferirFornecedor = async () => {
      conferiu = true;
      // G-08: a linha do fornecedor (com o código) cabe no cartão, sem rolagem lateral
      const linha = page.locator(".lista-fornecedores li").first();
      await expect(linha).toBeVisible();
      const codigo = page.getByLabel("Código no fornecedor").first();
      const cartao = await page.locator("#s-forn").boundingBox();
      const caixa = await codigo.boundingBox();
      expect(cartao && caixa).toBeTruthy();
      expect(caixa!.x + caixa!.width).toBeLessThanOrEqual(cartao!.x + cartao!.width);
      expect(await linha.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBeTruthy();
      // tablet: o botão de remover (44 px) não passa da borda direita da linha do fornecedor
      if (!celular) {
        const remover = await linha.getByRole("button", { name: "Remover fornecedor" }).boundingBox();
        const caixaLinha = await linha.boundingBox();
        expect(remover && caixaLinha).toBeTruthy();
        expect(remover!.x + remover!.width).toBeLessThanOrEqual(caixaLinha!.x + caixaLinha!.width + 0.5);
      }
  };

  // formulário de produto: uma coluna no celular, sem rolagem lateral
  // G-08: cada seção da ficha do produto (novo e editar) cabe na tela, sem rolagem lateral
  for (const rota of ["/itens/produtos/novo", `/itens/produtos/${produtoM10.id}/editar`]) {
    conferiu = false;
    await page.goto(rota);
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    if (celular) {
      // CEL-09B: no celular as seções são as partes do cadastro
      const partes = page.getByTestId("item-form-celular").getByRole("tab");
      await expect(partes.first()).toBeVisible();
      const quantas = await partes.count();
      expect(quantas).toBeGreaterThan(5);
      for (let i = 0; i < quantas; i++) {
        await partes.nth(i).click();
        await expect(partes.nth(i)).toHaveAttribute("aria-selected", "true");
        await verificaLayout(page, { minimo, formularios: true });
        if (rota.endsWith("/editar") && (await page.locator("#s-forn").isVisible())) await conferirFornecedor();
      }
    } else if (touch) {
      const secoes = await page.locator(".form-nav a").evaluateAll((els) => els.map((e) => e.getAttribute("href") ?? ""));
      expect(secoes.length).toBeGreaterThan(5);
      for (const secao of secoes) {
        await page.locator(`.form-nav a[href="${secao}"]`).click();
        await expect(page.locator(secao)).toBeInViewport({ ratio: 0.01 });
        await verificaLayout(page, { minimo, formularios: touch });
        if (secao === "#s-forn" && rota.endsWith("/editar")) await conferirFornecedor();
      }
    }
    // a linha do fornecedor do produto editado tem de ter sido vista, não só pulada
    if ((celular || touch) && rota.endsWith("/editar")) expect(conferiu, "conferência da linha do fornecedor").toBe(true);
    if (touch) expect(await page.evaluate(() => innerWidth)).toBe(info.project.use.viewport!.width);
  }
  await page.goto("/cadastros/funcionarios");
  await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
  if (touch) await verificaLayout(page, { minimo });

  for (const rota of ["/cadastros/auxiliares", "/itens/auxiliares"]) {
    await page.goto(rota);
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    if (touch) await verificaLayout(page, { minimo });
  }
});

test("remover o contato do meio preserva os valores e o foco do último", async ({ page }, info) => {
  await cadastrarEmpresa(page, "Contatos", emailUnico("rob24", info), { nome: "Admin" });
  await page.goto("/cadastros/clientes/novo?completo=1");
  await abrirParte(page, "Contatos");
  const nomes = page.getByLabel("Nome do contato", { exact: true });
  for (const nome of ["Compras", "Vendas", "Financeiro"]) {
    await page.getByRole("button", { name: "Adicionar contato" }).click();
    await nomes.last().fill(nome);
  }
  // Disparar sem transferir o foco ao botão permite detectar a remontagem do campo.
  await page.getByRole("button", { name: "Remover contato" }).nth(1).dispatchEvent("click");
  await expect(nomes).toHaveCount(2);
  await expect(nomes.first()).toHaveValue("Compras");
  await expect(nomes.last()).toHaveValue("Financeiro");
  await expect(nomes.last()).toBeFocused();
});
