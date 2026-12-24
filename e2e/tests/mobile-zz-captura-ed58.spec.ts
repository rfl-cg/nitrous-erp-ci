import { expect, test, type Page, type TestInfo } from "@playwright/test";
import { API_BASE as base } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { emailUnico, entrar, SENHA } from "./helpers/empresa";
import { aplicarTema, semRolagemLateral } from "./helpers/layout";
import { contextoDoPerfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// Temporária: também nos perfis de toque.
// Só para conferir o visual (não vai ao repositório): captura as telas da edicao-58 e reprova no fim para o relatório subir.
const DIA = "2026-11-12";
const TAMANHOS: Record<string, readonly (readonly [number, number])[]> = {
  desktop: [[1920, 1080], [1366, 768], [1024, 768]],
  "tablet-retrato": [[820, 1180]],
  celular: [[390, 844]],
};

async function capturar(page: Page, info: TestInfo, nome: string, alvo: string) {
  for (const [w, h] of TAMANHOS[info.project.name] ?? []) {
    await page.setViewportSize({ width: w, height: h });
    for (const tema of ["light", "dark"] as const) {
      await aplicarTema(page, tema);
      await page.getByTestId(alvo).filter({ visible: true }).first().evaluate((e) => e.scrollIntoView({ block: "center" }));
      await expect(page.getByTestId(alvo).filter({ visible: true }).first()).toBeInViewport();
      await info.attach(`${nome}-${w}-${tema}`, { body: await page.screenshot({ animations: "disabled" }), contentType: "image/png" });
      if (nome === "fila") await expect.soft(page.getByTestId("am-abrir-alcada")).toBeInViewport({ ratio: 1 });
      await semRolagemLateral(page);
    }
  }
}

test("capturas da edicao-58", async ({ page, request, browser }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const api = await empresaPorApi(request, { prefixo: "captura58", empresa: "Captura E2E", nome: "Dono Captura", base }, info);
  const { email, get, post, put } = api;
  const lojas = await get("/lojas");
  const unidades = await get("/unidades");
  const tabela = (await get("/tabelas-preco"))[0].id as string;
  const nomes = ["Arroz tipo 1 pacote de 5 kg", "Feijão carioca 1 kg", "Óleo de soja 900 ml", "Açúcar refinado 1 kg", "Café torrado e moído 500 g", "Farinha de trigo 1 kg", "Macarrão espaguete 500 g", "Sal refinado 1 kg", "Molho de tomate tradicional 340 g"];
  const produtos: string[] = [];
  for (const nome of nomes) {
    produtos.push((await post("/produtos", { nome, unidade_id: unidades[0].id, custo: "10,00", despesas_acessorias: "0", precos: [{ tabela_id: tabela, valor: "20,00" }], lojas: [{ loja_id: lojas[0].id, minimo: "1", maximo: "100", atual: "50" }] })).id as string);
  }
  const grupo = (await post("/grupos-acesso", { nome: "Aprovadores captura", permissoes: ["alcada.aprovar", "alcada.ver", "estoque.compras.ver", "mcp.aprovar", "mcp.aprovacoes.ver"] })).id as string;
  const emailAp = emailUnico("aprovcaptura", info);
  await post("/funcionarios", { nome: "Gerente Aprovador", email: emailAp, lojas: [lojas[0].id], horario: { entrada: "00:00", inicio_almoco: "12:00", fim_almoco: "12:00", saida: "23:59", dias: [0, 1, 2, 3, 4, 5, 6] }, acesso: { permitir: true, grupo_id: grupo, senha: SENHA } });
  const forn = (await post("/fornecedores", { tipo_pessoa: "PJ", nome: "Atacadão do Vale", razao_social: "Atacadão do Vale Ltda", documento: "04221987000125", email: "forn@nitrous.test" })).id as string;
  const outro = (await post("/fornecedores", { tipo_pessoa: "PJ", nome: "Distribuidora Serra Azul", razao_social: "Distribuidora Serra Azul Ltda", documento: "11444777000161", email: "forn2@nitrous.test" })).id as string;
  const sits = await get("/situacoes-compra");
  const linhas = (qtd: (i: number) => string, ids = produtos.slice(0, 8)) => ids.map((item_id, i) => ({ item_id, quantidade: qtd(i), custo_unit: "10,00" }));
  const compra = (await post("/compras-produtos", { fornecedor_id: forn, data_emissao: DIA, situacao_id: sits[0].id, itens: linhas(() => "10") })).id as string;
  await put(`/compras-produtos/${compra}/situacao`, { situacao_id: sits[2].id });
  await put("/config/alcada", { tipo: "compra", limite: "100,00", ativo: true });

  await entrar(page, email, { exato: true, aguardarSaida: true });
  await page.goto(`/estoque/compras-produtos/${compra}/editar`);
  await page.getByLabel(`Quantidade de ${nomes[1]}`).fill("4");
  await page.getByTestId("salvar-compra").click();
  await expect(page.getByTestId("aprovacao-alteracao")).toBeVisible();
  await page.getByTestId("solicitar-alteracao").click();
  await expect(page.getByTestId("aprovacao-alteracao")).toContainText("Pedido enviado");

  // pedido com muitas mudanças
  const muitas = { fornecedor_id: outro, data_emissao: DIA, situacao_id: sits[2].id, itens: linhas((i) => (i === 0 ? "10" : "3"), [...produtos.slice(0, 6), produtos[8]]) };
  const r = await request.put(`${base ?? ""}/v1/compras-produtos/${compra}`, { headers: api.cabecalho, data: muitas });
  expect(r.status()).toBe(409);
  await post("/aprovacoes", { tipo: "compra", alvo_id: compra, alteracao: true });

  const ctx = await contextoDoPerfil(browser, info);
  const ap = await ctx.newPage();
  await entrar(ap, emailAp, { exato: true, aguardarSaida: true });
  await ap.goto(`/estoque/compras-produtos?compra=${compra}`);
  await expect(ap.getByTestId("aprovacao-mudancas").filter({ visible: true }).first()).toBeVisible();
  await capturar(ap, info, "gaveta", "aprovacao-mudancas");
  await ap.goto("/configuracoes/aprovacoes-mcp");
  await expect(ap.getByTestId("aprovacao-mudancas").filter({ visible: true }).first()).toBeVisible();
  const medidas = await ap.getByTestId("aprovacao-mudancas").filter({ visible: true }).first().evaluate((ul) => {
    const campo = ul.parentElement as HTMLElement;
    const cartao = campo.parentElement as HTMLElement;
    const regras: string[] = [];
    const ver = (lista: CSSRuleList) => {
      for (const r of Array.from(lista)) {
        const sub = (r as CSSGroupingRule).cssRules;
        if (r instanceof CSSStyleRule && r.style.gridColumnStart && (campo.matches(r.selectorText) || r.selectorText.includes("aprov-mudancas"))) regras.push(`${r.selectorText} => ${r.style.gridColumnStart}/${r.style.gridColumnEnd} casa=${campo.matches(r.selectorText)}`);
        if (sub) ver(sub);
      }
    };
    for (const f of Array.from(document.styleSheets)) ver(f.cssRules);
    const c = getComputedStyle(campo);
    return JSON.stringify({ classe: campo.className, col: `${c.gridColumnStart}/${c.gridColumnEnd}`, ws: c.whiteSpace, campo: campo.getBoundingClientRect().width, cartao: cartao.getBoundingClientRect().width, grade: getComputedStyle(cartao).gridTemplateColumns, regras, agente: navigator.userAgent });
  });
  console.log("MEDIDAS", info.project.name, medidas);
  await capturar(ap, info, "fila", "aprovacao-mudancas");
  await ctx.close();

  expect("capturas prontas", "reprova de propósito para o relatório subir").toBe("");
});
