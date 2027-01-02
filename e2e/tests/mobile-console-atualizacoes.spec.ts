import { expect, test } from "@playwright/test";
import { conferirLayout, criarDono, entrarNoConsole, irPara } from "./helpers/console";
import { TEMPO } from "./helpers/tempos";

// CD-24: tela «Atualizações» do console. Os dados são simulados no navegador (a conferência real fica desligada e não toca a rede).

const QUANDO = "2030-12-31T09:00:00Z";
const componente = (mais: Record<string, unknown>) => ({
  ecossistema: "go", nome: "github.com/exemplo/biblioteca", titulo: "github.com/exemplo/biblioteca", descricao: "Biblioteca do servidor", area: "servidor",
  atual: "v1.2.3", nova: "v1.2.4", motivo: "correcoes", gravidade: "", risco: "baixo", falhas: [], link: "https://pkg.go.dev/github.com/exemplo/biblioteca?tab=versions", ...mais,
});
const LONGO = "github.com/organizacao-de-exemplo/nome-de-modulo-muito-longo-sem-espacos/subpacote/v12";
const itens = [
  componente({ nome: LONGO, titulo: LONGO, atual: "v12.0.0-20301231235959-abcdefabcdef", nova: "v12.4.0", motivo: "seguranca", gravidade: "alta", risco: "medio", falhas: ["GHSA-aaaa-bbbb-cccc", "GO-2030-0001"] }),
  componente({ ecossistema: "npm", nome: "react", titulo: "react", descricao: "Biblioteca da interface", area: "interface", atual: "19.0.0", nova: "20.0.0", motivo: "maior", risco: "alto" }),
  componente({ nome: "github.com/exemplo/sem-correcao", titulo: "github.com/exemplo/sem-correcao", conferido_em: QUANDO, nova: "", motivo: "seguranca", risco: "", falhas: ["GO-2030-0002"] }),
];
const pagina = (mais: Record<string, unknown> = {}) => ({
  ativo: true,
  resumo: { total: 229, em_dia: 212, sem_comparacao: 2, falhas_seguranca: 2, pior_gravidade: "alta", recomendadas: 3, sem_urgencia: 12, conferido_em: QUANDO, falhas_sem_conferencia: 0, falhas_conferidas_em: QUANDO },
  fontes: [{ codigo: "npm", nome: "Bibliotecas da interface", disponivel: false, atualizado_em: QUANDO }, { codigo: "osv", nome: "Falhas de segurança conhecidas", disponivel: true, atualizado_em: QUANDO }],
  itens, total: itens.length, pagina: 1, por_pagina: 25, ...mais,
});

test("atualizações: conferência desativada, lista, filtro e pedido com motivo", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { email, segredo } = await criarDono(page, request, info);
  await entrarNoConsole(page, email, segredo);

  // servidor real: desligada por padrão
  await irPara(page, /^Atualizações$/);
  await expect(page.getByRole("heading", { level: 1, name: "Atualizações", exact: true })).toBeVisible();
  await expect(page.getByText("Conferência de versões desativada")).toBeVisible();
  await conferirLayout(page, info, "Atualizações desativada");

  const filtros: string[] = [];
  const pedidos: Record<string, unknown>[] = [];
  await page.route("**/v1/plataforma/atualizacoes*", (rota) => {
    const filtro = new URL(rota.request().url()).searchParams.get("filtro") ?? "";
    filtros.push(filtro);
    const lista = filtro === "interface" ? itens.filter((i) => i.area === "interface") : itens;
    const comIssue = lista.map((i) => (pedidos.length && i.nome === "react" ? { ...i, issue: 41, issue_link: "https://github.com/exemplo/repo/issues/41" } : i));
    return rota.fulfill({ json: pagina({ itens: comIssue, total: comIssue.length }) });
  });
  await page.route("**/v1/plataforma/atualizacoes/pedidos", (rota) => {
    pedidos.push(rota.request().postDataJSON());
    return rota.fulfill({ status: 201, json: { issue: 41 } });
  });
  await page.reload();

  await expect(page.getByText("Atualizações disponíveis")).toBeVisible();
  await expect(page.getByText(/Bibliotecas da interface: última conferência completa em/)).toBeVisible();
  await expect(page.getByText("gravidade máxima: alta")).toBeVisible();
  await expect(page.getByText("de 229")).toBeVisible();
  await expect(page.getByText("Sem versão nova publicada")).toBeVisible();
  await expect(page.getByRole("link", { name: /GHSA-aaaa-bbbb-cccc/ })).toHaveAttribute("href", "https://osv.dev/vulnerability/GHSA-aaaa-bbbb-cccc");
  await expect(page.getByRole("button", { name: /^Pedir atualização de / })).toHaveCount(2);
  await conferirLayout(page, info, "Atualizações com dados");

  const grupo = page.getByRole("group", { name: "Filtro de atualizações" });
  await grupo.getByRole("button", { name: "Interface" }).click();
  await expect(page.locator("tr[data-componente]")).toHaveCount(1);
  await expect(page).toHaveURL(/#atualizacoes\?filtro=interface/);
  expect(filtros).toContain("interface");

  await page.getByRole("button", { name: "Pedir atualização de react" }).click();
  const modal = page.getByRole("dialog", { name: "Pedir atualização" });
  await expect(modal).toContainText("react de 19.0.0 para 20.0.0");
  await modal.getByRole("button", { name: "Abrir issue de atualização" }).click(); // sem motivo não envia
  expect(pedidos).toHaveLength(0);
  await modal.getByLabel(/Motivo/).fill("incluir no próximo lote de publicação");
  await modal.getByRole("button", { name: "Abrir issue de atualização" }).click();
  await expect(modal).toBeHidden();
  await expect(page.getByRole("status").filter({ hasText: "Issue nº 41 aberta" })).toBeVisible();
  await expect(page.locator('tr[data-componente="react"]')).toContainText("Issue nº 41");
  // CON-69E: a issue abre pelo link, e a revisão sem número de versão não conta como em dia
  await expect(page.locator('tr[data-componente="react"]').getByRole("link", { name: /Issue nº 41/ })).toHaveAttribute("href", "https://github.com/exemplo/repo/issues/41");
  await expect(page.getByText("2 sem número de versão para comparar", { exact: false })).toBeVisible();
  expect(pedidos).toEqual([{ ecossistema: "npm", nome: "react", versao: "20.0.0", motivo: "incluir no próximo lote de publicação" }]);
});

test("atualizações: antes da primeira conferência e com todas em dia", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const { email, segredo } = await criarDono(page, request, info);
  let resposta = pagina({ resumo: { total: 0, em_dia: 0, falhas_seguranca: 0, pior_gravidade: "", recomendadas: 0, sem_urgencia: 0, falhas_sem_conferencia: 0 }, fontes: [], itens: [], total: 0 });
  await page.route("**/v1/plataforma/atualizacoes*", (rota) => rota.fulfill({ json: resposta }));
  await entrarNoConsole(page, email, segredo);
  await irPara(page, /^Atualizações$/);
  await expect(page.getByText("Primeira conferência pendente")).toBeVisible();
  await conferirLayout(page, info, "Atualizações antes da primeira conferência");

  resposta = pagina({ resumo: { total: 229, em_dia: 229, falhas_seguranca: 0, pior_gravidade: "", recomendadas: 0, sem_urgencia: 0, conferido_em: QUANDO, falhas_sem_conferencia: 0, falhas_conferidas_em: QUANDO }, fontes: [], itens: [], total: 0 });
  await page.reload();
  await expect(page.getByText("Nenhuma atualização disponível")).toBeVisible();
  await expect(page.getByText(/nenhuma falha conhecida, conferidas em/)).toBeVisible();

  // a base de falhas nunca respondeu: nada de «nenhuma falha conhecida» nem «em dia»
  resposta = pagina({ resumo: { total: 229, em_dia: 0, falhas_seguranca: 0, pior_gravidade: "", recomendadas: 0, sem_urgencia: 0, conferido_em: QUANDO, falhas_sem_conferencia: 49 },
    fontes: [{ codigo: "osv", nome: "Falhas de segurança conhecidas", disponivel: false }], itens: [], total: 0 });
  await page.reload();
  await expect(page.getByText("Falhas de segurança ainda não conferidas", { exact: true })).toBeVisible();
  await expect(page.getByText("falhas de segurança ainda não conferidas", { exact: true })).toBeVisible();
  await expect(page.getByText(/nenhuma falha conhecida/)).toHaveCount(0);
  await expect(page.getByText("Nenhuma atualização disponível")).toHaveCount(0);
  await conferirLayout(page, info, "Atualizações sem a conferência de falhas");

  // um registro sem resposta: a lista vazia não afirma que está tudo em dia
  resposta = pagina({ resumo: { total: 229, em_dia: 200, falhas_seguranca: 0, pior_gravidade: "", recomendadas: 0, sem_urgencia: 0, conferido_em: QUANDO, falhas_sem_conferencia: 0, falhas_conferidas_em: QUANDO }, itens: [], total: 0 });
  await page.reload();
  await expect(page.getByText("Conferência de versões incompleta")).toBeVisible();
  await expect(page.getByText("29 componentes não foram confirmados", { exact: false })).toBeVisible();
  await expect(page.getByText(/estão em dia/)).toHaveCount(0);

  // nenhum registro de versões respondeu, mas a base de falhas sim: as falhas aparecem
  resposta = pagina({ resumo: { total: 229, em_dia: 0, falhas_seguranca: 1, pior_gravidade: "alta", recomendadas: 0, sem_urgencia: 0, falhas_sem_conferencia: 0, falhas_conferidas_em: QUANDO },
    itens: [componente({ nova: "", motivo: "seguranca", risco: "", falhas: ["GO-2030-0002"] })], total: 1 });
  await page.reload();
  await expect(page.getByRole("link", { name: /GO-2030-0002/ })).toBeVisible();
  await expect(page.getByText("Versão nova ainda não conferida")).toBeVisible();
  await expect(page.getByText("versões ainda não conferidas")).toHaveCount(3);
  await conferirLayout(page, info, "Atualizações só com as falhas conferidas");
});
