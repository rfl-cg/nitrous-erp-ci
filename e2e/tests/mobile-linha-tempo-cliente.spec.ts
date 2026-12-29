import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { expect, test } from "@playwright/test";
import { semRolagemLateral, verificaLayout } from "./helpers/layout";
import { abrirRegistro } from "./helpers/cadastro";

// CRM-G01: a aba «Linha do tempo» na ficha do cliente (computador e toque): fatos de vários módulos do mais recente ao mais antigo,
// filtro por tipo, rolagem infinita por cursor e link para a origem. Sem asserção amarrada ao nome do perfil: só isMobile/largura.

const run = Date.now().toString(36);

test("a ficha do cliente mostra a linha do tempo com filtro e rolagem infinita", async ({ page }, info) => {
  const email = emailUnico("lt", info);
  await cadastrarEmpresa(page, `Linha do tempo ${info.project.name} ${run}`, email, { nome: "Admin LT" });
  const api = await apiLogada(page.request, email);
  const headers = api.cabecalho;

  const cli = await page.request.post("/v1/clientes", { headers, data: { tipo_pessoa: "PF", nome: `Mercadinho Linha ${run}` } });
  expect(cli.ok(), await cli.text()).toBeTruthy();
  const clienteId = (await cli.json()).id as string;

  // um retorno e 34 tarefas ligadas ao cliente: 35 fatos «agendado», mais que a primeira página (30)
  // data-real: a linha do tempo mostra «Hoje» para o que acabou de ser criado; o início da agenda é relativo de propósito
  const inicio = new Date(Date.now() + 2 * 86_400_000).toISOString();
  const retorno = await page.request.post("/v1/agenda/itens", { headers, data: { tipo: "retorno", titulo: `Ligar sobre a proposta ${run}`, inicio, pessoa_id: clienteId } });
  expect(retorno.ok(), await retorno.text()).toBeTruthy();
  for (let i = 1; i <= 34; i++) {
    const r = await page.request.post("/v1/agenda/itens", { headers, data: { tipo: "tarefa", titulo: `Tarefa ${i}`, inicio, pessoa_id: clienteId, lembretes: [] } });
    expect(r.ok(), await r.text()).toBeTruthy();
  }

  await page.goto(`/cadastros/clientes/${clienteId}`);
  await abrirRegistro(page, "Linha do tempo", "linha");
  const lista = page.locator(".lt-item");
  await expect(lista.first()).toBeVisible();
  await expect(page.locator(".lt-dia").first()).toHaveText("Hoje");

  // rolagem infinita: o fim da lista pede a página seguinte (cursor) e os 35 aparecem sem repetir
  await page.locator(".lt-mais").scrollIntoViewIfNeeded();
  await expect(lista).toHaveCount(35);
  await expect(page.getByText("Início do histórico")).toBeVisible();
  await expect(page.locator(".lt-item", { hasText: `Ligar sobre a proposta ${run}` })).toHaveCount(1);
  // cada fato leva à origem
  await expect(page.locator(".lt-titulo a[href='/agenda']").first()).toBeVisible();

  // filtro por tipo: só o que o usuário pode ver aparece como opção; um tipo sem fatos mostra o estado vazio
  const filtros = page.getByRole("group", { name: "Filtrar por tipo" });
  await filtros.getByRole("button", { name: "Agenda" }).click();
  await expect(lista.first()).toBeVisible();
  await filtros.getByRole("button", { name: "Agenda" }).click();
  await filtros.getByRole("button", { name: "Títulos" }).click();
  await expect(page.getByText("Nenhum resultado neste filtro")).toBeVisible();
  await page.getByRole("button", { name: "Limpar" }).click();
  await expect(lista.first()).toBeVisible();

  // período: um intervalo antigo não traz nada
  await page.getByLabel("De", { exact: true }).fill("2000-01-01");
  await page.getByLabel("Até", { exact: true }).fill("2000-01-31");
  await expect(page.getByText("Nenhum resultado neste filtro")).toBeVisible();

  if (info.project.use.isMobile) await verificaLayout(page, { conteudo: ".lt-titulo, .lt-filtros .chip" });
  else await semRolagemLateral(page, { referencia: "janela" });
});
