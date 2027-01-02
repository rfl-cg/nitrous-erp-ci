import { test, expect } from "@playwright/test";
import { criarPedidoPublico } from "./helpers/pedido-publico";
import { entrar, SENHA } from "./helpers/empresa";
import { conferirAlturaDeToque, semRolagemLateral } from "./helpers/layout";
import { contextoDoPerfil, perfil } from "./helpers/perfil";
import { emailUnico } from "./helpers/unico";
import { abrirLink } from "./helpers/pedido-celular";

// LINK-01: validade do link público («Vale até»), cancelar, a página do link cancelado, gerar outro e os prazos em Dados da empresa.
const AVISO = "Este link não existe mais ou venceu. Solicite um novo à loja.";

test("link do orçamento: vale até, cancelar, página indisponível, gerar novo e prazos", async ({ browser }, info) => {
  const { toque } = perfil(info);
  const ctx = await contextoDoPerfil(browser, info, { desktop: true });
  const page = await ctx.newPage();
  const publico = await (await contextoDoPerfil(browser, info, { desktop: true })).newPage();
  try {
    const email = emailUnico(`link01.${info.project.name}`);
    const { pedido } = await criarPedidoPublico(page.request, "Link Validade E2E", email, { valorPrincipal: "100.00", nomes: { produto: "Produto com Link" } });
    await entrar(page, email, { senha: SENHA, aguardarSaida: true });
    await page.goto(`/orcamentos/${pedido.id}`);
    await abrirLink(page, info);

    const validade = page.getByTestId("link-validade");
    await expect(validade).toHaveAttribute("data-situacao", "ativo");
    await expect(validade).toContainText(/Válida até \d{2}\/\d{2}\/\d{4}/);
    const cancelar = validade.getByRole("button", { name: "Cancelar link" });
    if (toque) conferirAlturaDeToque((await cancelar.boundingBox())?.height ?? 0);
    await semRolagemLateral(page);

    await publico.goto(`/p/${pedido.token}`);
    await expect(publico.getByText("Produto com Link")).toBeVisible();

    await cancelar.click();
    await page.getByRole("dialog").getByRole("button", { name: "Cancelar link" }).click();
    await expect(validade).toHaveAttribute("data-situacao", "cancelado");
    await expect(page.getByTestId("link-pedido")).toHaveCount(0);

    await publico.reload();
    await expect(publico.getByText(AVISO)).toBeVisible();
    await expect(publico.getByText("Produto com Link")).toHaveCount(0);
    await semRolagemLateral(publico);

    await validade.getByRole("button", { name: "Gerar novo link" }).click();
    await expect(validade).toHaveAttribute("data-situacao", "ativo");
    const novo = page.getByTestId("link-pedido");
    await expect(novo).toBeVisible();
    await expect(novo).not.toHaveAttribute("href", new RegExp(pedido.token));
    await publico.goto(new URL((await novo.getAttribute("href"))!).pathname);
    await expect(publico.getByText("Produto com Link")).toBeVisible();

    await page.goto("/configuracoes/empresa");
    const cartao = page.getByTestId("validade-links");
    const campo = cartao.getByLabel("Orçamento e venda (dias)");
    await expect(campo).toHaveValue("90");
    await campo.fill("45");
    await cartao.getByRole("button", { name: "Salvar validade" }).click();
    await expect(page.getByText("Validade dos links atualizada")).toBeVisible();
    await page.reload();
    await expect(campo).toHaveValue("45");
    await semRolagemLateral(page);
  } finally {
    await publico.context().close();
    await ctx.close();
  }
});
