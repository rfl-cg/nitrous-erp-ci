// Temporário (CEL-06): não entra no branch. No computador e no tablet mede as caixas das telas de venda, para comparar
// o lote e o pacote; no celular tira as capturas. Falha de propósito no fim, para o relatório subir com os anexos.
// data-real-arquivo: a lista de vendas e orçamentos abre no mês corrente
import { expect, test, type Page, type TestInfo } from "@playwright/test";
import { hoje } from "./datas";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar, SENHA } from "./helpers/empresa";
import { assentar, semEsqueleto } from "./helpers/esperas";
import { respostaProblema } from "./helpers/falhar-rota";
import { aplicarTema, TEMAS } from "./helpers/layout";
import { contextoDoPerfil, perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";
import { emailUnico } from "./helpers/unico";

async function preparar(request: Parameters<typeof empresaPorApi>[0], info: TestInfo) {
  const api = await empresaPorApi(request, { prefixo: "cel06caixas", empresa: "Comercial Capturas", nome: "Dona das Capturas" }, info);
  const lojas = await api.get("/lojas");
  const unidades = await api.get("/unidades");
  const tabela = (await api.get("/tabelas-preco"))[0].id as string;
  const produto = async (nome: string, preco: string) =>
    (await api.post("/produtos", { nome, unidade_id: unidades[0].id, custo: "5,00", despesas_acessorias: "0", precos: [{ tabela_id: tabela, valor: preco }], lojas: [{ loja_id: lojas[0].id, atual: "900" }] })).id as string;
  const arroz = await produto("Arroz Tipo 1 5 kg", "27,90");
  const longo = await produto("Balcão refrigerado vertical para frios e laticínios com quatro portas de vidro temperado", "1234567,89");
  const curto = (await api.post("/clientes", { tipo_pessoa: "PF", nome: "Mercadinho São Jorge" })).id as string;
  const comprido = (await api.post("/clientes", { tipo_pessoa: "PJ", nome: "Supermercado Cooperativa dos Produtores Rurais do Recôncavo Baiano", razao_social: "Cooperativa dos Produtores Rurais do Recôncavo Baiano Ltda" })).id as string;
  const venda = await api.post("/vendas", { cliente_id: curto, data: hoje(), itens: [{ item_id: arroz, quantidade: "30" }] });
  const grande = await api.post("/vendas", { cliente_id: comprido, data: hoje(), itens: [{ item_id: longo, quantidade: "1" }, { item_id: arroz, quantidade: "40" }] });
  const orc = await api.post("/orcamentos", { cliente_id: curto, data: hoje(), validade_ate: hoje(), itens: [{ item_id: arroz, quantidade: "10", desconto: "25", desconto_tipo: "percentual" }] });
  const grupo = (await api.post("/grupos-acesso", { nome: "Aprovadores capturas", permissoes: ["alcada.aprovar", "alcada.ver", "vendas.orcamentos.ver", "vendas.vendas.ver"] })).id as string;
  const emailAp = emailUnico("cel06ap", info);
  await api.post("/funcionarios", { nome: "Gerente Aprovador", email: emailAp, lojas: [lojas[0].id], horario: { entrada: "00:00", inicio_almoco: "12:00", fim_almoco: "12:00", saida: "23:59", dias: [0, 1, 2, 3, 4, 5, 6] }, acesso: { permitir: true, grupo_id: grupo, senha: SENHA } });
  await api.put("/config/alcada", { tipo: "venda", limite_desconto: "10", ativo: true });
  await api.post("/aprovacoes", { tipo: "venda", alvo_id: orc.id });
  return { api, venda, grande, orc, emailAp };
}

const pronto = async (page: Page) => {
  await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
  await semEsqueleto(page);
  await assentar(page);
};

const caixas = (page: Page) =>
  page.evaluate(() =>
    [...document.querySelectorAll<HTMLElement>("body *")]
      .filter((e) => !e.closest("svg *, .toast, .toasts") && e.getClientRects().length > 0 && getComputedStyle(e).visibility !== "hidden")
      .map((e) => {
        const r = e.getBoundingClientRect();
        return `${e.tagName.toLowerCase()}.${String(e.getAttribute("class") ?? "").trim().split(/\s+/).join(".")} ${Math.round(r.x)},${Math.round(r.y)} ${Math.round(r.width)}x${Math.round(r.height)}`;
      }),
  );

test("caixas de venda no computador e no tablet; capturas no celular", async ({ page, request, browser }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const d = await preparar(request, info);
  await entrar(page, d.api.email, { titulo: "Dona" });
  const { celular, toque } = perfil(info);

  const ctxAp = await contextoDoPerfil(browser, info);
  const ap = await ctxAp.newPage();
  await entrar(ap, d.emailAp, { exato: true, aguardarSaida: true });

  if (!celular) {
    const medidas: Record<string, string[]> = {};
    const larguras = toque ? [perfil(info).largura] : [1920, 1366];
    for (const largura of larguras) {
      if (!toque) for (const p of [page, ap]) await p.setViewportSize({ width: largura, height: largura === 1920 ? 1080 : 768 });
      const medir = async (nome: string, p: Page = page) => {
        await pronto(p);
        medidas[`${largura} ${nome}`] = await caixas(p);
        await info.attach(`foto ${largura} ${nome}`, { body: await p.screenshot({ fullPage: true }), contentType: "image/png" });
      };
      await page.goto("/vendas");
      await medir("vendas");
      await page.getByRole("button", { name: /^Busca avançada/ }).click();
      await medir("vendas com busca avançada");
      await page.goto("/orcamentos");
      await medir("orçamentos");
      await page.goto(`/vendas/${d.grande.id}`);
      await medir("venda");
      await page.getByRole("tab", { name: "Pagamento" }).click();
      await medir("venda pagamento");
      await page.goto(`/orcamentos/${d.orc.id}`);
      await medir("orçamento aguardando aprovação");
      await ap.goto(`/orcamentos/${d.orc.id}`);
      await medir("orçamento de quem aprova", ap);
    }
    await info.attach("caixas", { body: JSON.stringify(medidas), contentType: "application/json" });
  } else {
    const foto = async (nome: string, p: Page = page, temas: readonly string[] = TEMAS) => {
      for (const tema of temas) {
        await aplicarTema(p, tema);
        await assentar(p);
        await info.attach(`foto ${nome} ${tema}`, { body: await p.screenshot(), contentType: "image/png" });
      }
      await aplicarTema(p, "light");
    };
    const dobrar = (p: Page) =>
      p.evaluate(() => {
        const els = [...document.querySelectorAll<HTMLElement>("body *")];
        const t = els.map((e) => parseFloat(getComputedStyle(e).fontSize));
        els.forEach((e, i) => (e.style.fontSize = `${t[i] * 2}px`));
      });
    const tocar = async (nome: string, p: Page = page) => p.getByRole("button", { name: nome, exact: true }).click();
    const esperarFolha = async (p: Page = page) => {
      await expect(p.locator(".cel-folha")).toBeVisible();
      await assentar(p);
    };
    const fecharFolha = async (p: Page = page) => {
      await p.keyboard.press("Escape");
      await expect(p.locator(".cel-folha")).toHaveCount(0);
    };

    await page.goto("/vendas");
    await pronto(page);
    await expect(page.getByTestId("linha-venda").first()).toBeVisible();
    await foto("01 vendas");
    await page.getByRole("button", { name: /^Filtros/ }).click();
    await esperarFolha();
    await foto("02 filtro");
    await fecharFolha();
    await tocar("Mais ações");
    await esperarFolha();
    await foto("03 mais ações da lista", page, ["light"]);
    await tocar("Selecionar");
    await page.getByTestId("linha-venda").first().getByRole("checkbox").check();
    await foto("04 seleção");
    await tocar("Fechar seleção");
    await dobrar(page);
    await foto("05 vendas texto 200", page, ["light"]);

    await page.goto("/orcamentos");
    await pronto(page);
    await expect(page.getByTestId("linha-orcamento").first()).toBeVisible();
    await foto("06 orçamentos", page, ["light"]);

    await page.goto(`/vendas/${d.grande.id}`);
    await pronto(page);
    await foto("07 venda");
    await page.locator(".vd-recolhivel > summary").first().scrollIntoViewIfNeeded();
    await foto("08 venda rolada", page, ["light"]);
    await tocar("Enviar");
    await esperarFolha();
    await foto("09 enviar", page, ["light"]);
    await fecharFolha();
    await tocar("Mais ações");
    await esperarFolha();
    await foto("10 mais ações da venda", page, ["light"]);
    await fecharFolha();
    await dobrar(page);
    await foto("11 venda texto 200", page, ["light"]);

    await page.goto(`/orcamentos/${d.orc.id}`);
    await pronto(page);
    await foto("12 orçamento aguardando", page, ["light"]);
    await ap.goto(`/orcamentos/${d.orc.id}`);
    await pronto(ap);
    await foto("13 orçamento de quem aprova", ap, ["light"]);
    await tocar("Analisar aprovação", ap);
    await expect(ap.getByTestId("aprovar-celular")).toBeVisible();
    await foto("14 aprovação", ap);
    await tocar("Rejeitar", ap);
    await esperarFolha(ap);
    await foto("15 rejeitar", ap, ["light"]);

    await page.goto("/vendas");
    await pronto(page);
    await page.getByRole("searchbox").fill("zzzzz");
    await expect(page.getByTestId("linha-venda")).toHaveCount(0);
    await foto("16 sem resultado", page, ["light"]);

    await page.route(/\/v1\/orcamentos\?/, (r) => r.abort("internetdisconnected"));
    await page.goto("/orcamentos");
    await expect(page.getByText("Sem conexão com a internet")).toBeVisible({ timeout: 20_000 });
    await foto("17 sem conexão");
    await page.unroute(/\/v1\/orcamentos\?/);
    await page.route(/\/v1\/orcamentos\?/, (r) => r.fulfill(respostaProblema(500, "Erro interno")));
    await page.goto("/orcamentos");
    await expect(page.getByRole("alert").filter({ hasText: "Não foi possível carregar" })).toBeVisible({ timeout: 20_000 });
    await foto("18 erro", page, ["light"]);
  }
  await ctxAp.close();
  expect("relatório com anexos", "falha de propósito para o relatório subir").toBe("");
});
