import { expect, test } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { aplicarTema, rolagemLateral, semRolagemLateral } from "./helpers/layout";
import { noCelular } from "./helpers/relatorios";
import { hoje, somarDias } from "./datas";

// CEL-16A: relatórios no celular. No tablet as telas são as do computador, então este arquivo só vale abaixo de 768 px.
test("hub com busca, filtros em folha e envio agendado que não se perde ao girar o aparelho", async ({ page, request }, info) => {
  test.skip(!noCelular(page), "as vistas de celular valem abaixo de 768 px");
  const { email, post } = await empresaPorApi(request, { prefixo: "rel.cel", empresa: "Relatórios no Celular", nome: "Admin Celular" }, info);
  await post("/clientes", { tipo_pessoa: "PF", nome: "Maria Aparecida dos Santos Albuquerque de Vasconcelos", documento: "52998224725" });
  await entrar(page, email, { aguardarSaida: true });

  await page.goto("/relatorios");
  await expect(page.getByTestId("relatorios-hub")).toBeVisible();
  await page.getByRole("searchbox").fill("aniversariantes");
  await page.getByTestId("relatorio-aniversariantes").click();
  await expect(page.getByRole("heading", { level: 1 })).toContainText(/Aniversariantes/);

  await page.getByTestId("rel-busca").click();
  await expect(page.getByTestId("rel-busca-painel")).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(page.getByTestId("rel-busca-painel")).toBeHidden();

  await page.goto("/relatorios/cadastros/clientes");
  await expect(page.getByTestId("rel-tabela")).toContainText("Vasconcelos");
  for (const tema of ["light", "dark"]) {
    await aplicarTema(page, tema);
    await semRolagemLateral(page, { referencia: "janela", repetir: true });
  }
  await page.getByTestId("rel-agendar").click();
  await page.getByTestId("agendar-nome").fill("Clientes no celular");
  const tamanho = page.viewportSize()!;
  await page.setViewportSize({ width: 844, height: tamanho.width });
  await expect(page.getByTestId("agendar-nome")).toHaveValue("Clientes no celular");
  await page.setViewportSize(tamanho);
  await expect(page.getByTestId("agendar-nome")).toHaveValue("Clientes no celular");

  await page.goto("/relatorios/agendados");
  await expect(page.getByText("Nenhum envio agendado")).toBeVisible();
  await page.getByRole("button", { name: "Voltar" }).click();
  await expect(page).toHaveURL(/\/relatorios$/);
  await page.goto("/relatorios/personalizados");
  await expect(page.getByTestId("personalizado-novo")).toBeVisible();
  await semRolagemLateral(page, { referencia: "janela", repetir: true });
});

// Retorno em digitação sobrevive ao giro, o envio imediato diz para quem vai, a consulta sem conexão não vira lista vazia e um
// subtítulo de duas linhas não passa por cima do título.
test("giro com «Agendar retorno», destinatários do envio, falta de conexão e título sem sobreposição", async ({ page, context, request }, info) => {
  test.skip(!noCelular(page), "as vistas de celular valem abaixo de 768 px");
  const api = await empresaPorApi(request, { prefixo: "rel.cel2", empresa: "Relatórios no Celular 2", nome: "Admin Celular" }, info);
  const lojas = await api.get("/lojas");
  const servico = await api.post("/servicos", { nome: "Manutenção mensal", custo: "20", valor_venda: "100,00", lojas: [{ loja_id: lojas[0].id }] });
  const cliente = await api.post("/clientes", { nome: "Cliente Sumido", tipo_pessoa: "PF" });
  const situacoes = (await api.get("/situacoes-pedido")) as { id: string; nome: string; etapa: string }[];
  const concretizada = situacoes.find((s) => s.etapa === "venda" && s.nome === "Concretizada")!;
  for (const dias of [150, 120, 90]) {
    const v = await api.post("/vendas", { cliente_id: cliente.id, data: somarDias(hoje(), -dias), itens: [{ item_id: servico.id, quantidade: "1" }] }); // data-real: ciclo medido a partir de hoje
    await api.put(`/vendas/${v.id}/situacao`, { situacao_id: concretizada.id });
  }
  const opcoes = (await api.get("/relatorios-agendados/opcoes")) as { usuarios: { id: string; email: string }[] };
  await api.post("/relatorios-agendados", {
    nome: "Clientes diários", origem: "relatorio", relatorio_id: "clientes", formato: "pdf", frequencia: "diario", hora: "08:00",
    destinatarios: [opcoes.usuarios.find((u) => u.email === api.email)!.id], enviar_contador: false,
  });
  await entrar(page, api.email, { aguardarSaida: true });

  await page.goto("/relatorios/vendas/carteira-em-risco");
  await page.getByTestId("agendar-retorno").first().click();
  await page.getByTestId("agenda-titulo").fill("Ligar na segunda-feira");
  const tamanho = page.viewportSize()!;
  await page.setViewportSize({ width: 844, height: tamanho.width });
  await expect(page.getByTestId("agenda-titulo")).toHaveValue("Ligar na segunda-feira");
  await page.setViewportSize(tamanho);
  await expect(page.getByTestId("agenda-titulo")).toHaveValue("Ligar na segunda-feira");
  await page.keyboard.press("Escape");
  await expect(page.getByTestId("agenda-titulo")).toBeHidden();

  const caixas = await page.locator("button.cel-topo-sub").evaluate((botao) => {
    botao.firstChild!.textContent = "Todas as lojas · clientes sem compra há mais de um ciclo · Loja do Centro de Distribuição";
    const texto = document.createRange();
    texto.selectNodeContents(botao);
    return { titulo: botao.parentElement!.firstElementChild!.getBoundingClientRect().bottom, subtitulo: texto.getClientRects()[0]!.top };
  });
  expect(caixas.subtitulo).toBeGreaterThanOrEqual(caixas.titulo - 1);

  await page.goto("/relatorios/agendados");
  const cartao = page.getByTestId("agendado").filter({ hasText: "Clientes diários" });
  await cartao.getByTestId("agendado-enviar-agora").click();
  await expect(page.getByRole("dialog")).toContainText("1 destinatário: Admin Celular");
  await page.getByRole("dialog").getByRole("button", { name: "Cancelar" }).click();
  await expect(page.getByRole("dialog")).toBeHidden();

  await context.setOffline(true);
  await cartao.getByTestId("agendado-historico-abrir").click();
  const historico = page.getByTestId("agendado-historico");
  await expect(historico).toContainText("Sem conexão com a internet");
  await expect(historico.getByRole("button", { name: "Tentar novamente" })).toBeVisible();
  await expect(historico).not.toContainText("Nenhum envio");
  await context.setOffline(false);
  await expect(historico).toContainText("Nenhum envio");
});

test("o nome do relatório personalizado em digitação não se perde ao girar o aparelho", async ({ page, request }, info) => {
  test.skip(!noCelular(page), "as vistas de celular valem abaixo de 768 px");
  const api = await empresaPorApi(request, { prefixo: "rel.cel3", empresa: "Relatórios no Celular 3", nome: "Admin Celular" }, info);
  await entrar(page, api.email, { aguardarSaida: true });
  await page.goto("/relatorios/personalizados/novo");
  await page.getByTestId("fonte-clientes").click();
  await page.getByTestId("fonte-continuar").click();
  await page.getByTestId("pers-salvar").click();
  await page.getByTestId("pers-nome").fill("Nome em digitação");
  const tamanho = page.viewportSize()!;
  await page.setViewportSize({ width: 844, height: tamanho.width });
  await expect(page.getByTestId("pers-nome")).toHaveValue("Nome em digitação");
  await page.setViewportSize(tamanho);
  await expect(page.getByTestId("pers-nome")).toHaveValue("Nome em digitação");
});

// O cartão da tabela cresce com o texto: nome e endereço em várias linhas não escrevem por cima do campo seguinte, nem com a letra a 200 %.
test("cartões com nome e endereço compridos não sobrepõem os campos, também com a letra a 200 %", async ({ page, request }, info) => {
  test.skip(!noCelular(page), "as vistas de celular valem abaixo de 768 px");
  const api = await empresaPorApi(request, { prefixo: "rel.cel4", empresa: "Relatórios no Celular 4", nome: "Admin Celular" }, info);
  await api.post("/clientes", {
    tipo_pessoa: "PF", nome: "Comercial de Alimentos e Bebidas Nossa Senhora da Conceição Aparecida do Vale do Paraíba",
    documento: "52998224725",
    enderecos: [{ principal: true, logradouro: "Avenida Governador Antônio Carlos Magalhães de Albuquerque", numero: "1200", bairro: "Jardim das Acácias do Norte", cidade: "Feira de Santana", uf: "BA" }],
  });
  await entrar(page, api.email, { aguardarSaida: true });
  await page.setViewportSize({ width: 360, height: 740 });

  const sobrepostos = () => page.getByTestId("rel-tabela").evaluate((tabela) => {
    const ruins: string[] = [];
    const conferir = (caixas: Element[], nome: string) => {
      const emOrdem = caixas.map((el) => ({ el, r: el.getBoundingClientRect() })).filter((x) => x.r.height > 0).sort((a, b) => a.r.top - b.r.top);
      emOrdem.forEach(({ el, r }, i) => {
        if (el.scrollHeight > el.clientHeight + 1) ruins.push(`${nome} vaza: ${el.textContent?.slice(0, 40)}`);
        if (i && r.top < emOrdem[i - 1]!.r.bottom - 1) ruins.push(`${nome} sobreposta: ${el.textContent?.slice(0, 40)}`);
      });
    };
    for (const linha of tabela.querySelectorAll("tbody tr")) conferir([...linha.children], "célula");
    conferir([...tabela.querySelectorAll("tbody tr")], "linha");
    return ruins;
  });

  await page.goto("/relatorios/cadastros/clientes");
  await expect(page.getByTestId("rel-tabela")).toContainText("Magalhães de Albuquerque");
  expect(await sobrepostos()).toEqual([]);
  const dobrarLetra = () => page.evaluate(() => {
    const tamanhos = [...document.querySelectorAll<HTMLElement>("body *")].map((el) => [el, parseFloat(getComputedStyle(el).fontSize)] as const);
    for (const [el, px] of tamanhos) el.style.fontSize = `${px * 2}px`;
  });
  await dobrarLetra();
  expect(await sobrepostos()).toEqual([]);

  await page.goto("/relatorios/agendados");
  await expect(page.getByRole("link", { name: "Selecionar um relatório" })).toBeVisible();
  await dobrarLetra();
  expect(await rolagemLateral(page)).toBeLessThanOrEqual(1);
});
