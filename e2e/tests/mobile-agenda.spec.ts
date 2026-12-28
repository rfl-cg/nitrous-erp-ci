import { expect, test } from "@playwright/test";
import { assentar } from "./helpers/esperas";
import { verificaLayout, semRolagemLateral } from "./helpers/layout";
import { cadastrarEmpresa, emailUnico, apiLogada } from "./helpers/empresa";
import { hoje as hojeBR, somarDias } from "./datas";
import { TEMPO } from "./helpers/tempos";
import { acaoDaFicha } from "./helpers/cadastro";

// Agenda (AG-01..AG-06, fase F1): criar compromisso, reagendar (arrastar no computador; «Editar» no toque), camadas do sistema
// ligadas e desligadas (aniversário de cliente), «Agendar retorno» pela ficha do cliente e a lista de retornos em aberto.
// Roda no computador e nos perfis de toque (mobile-*.spec.ts).

const run = Date.now().toString(36);

test("agenda: item próprio, reagendar, camadas do sistema e retorno pela ficha do cliente", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const toque = !!info.project.use.hasTouch;
  const celular = toque && (info.project.use.viewport?.width ?? 1280) < 768;
  const minimo = toque ? 44 : 0;
  const email = emailUnico("agenda", info);
  await cadastrarEmpresa(page, `Agenda E2E ${info.project.name} ${run}`, email, { nome: "Admin Agenda" });
  const { cabecalho: headers, get } = await apiLogada(page.request, email);
  const hoje = hojeBR();
  const amanha = somarDias(hoje, 1);

  // Dados de apoio: um cliente para o retorno e um aniversariante amanhã (o ano não conta).
  const cli = await page.request.post("/v1/clientes", { headers, data: { tipo_pessoa: "PF", nome: `Mercadinho Azul ${run}` } });
  expect(cli.ok(), await cli.text()).toBeTruthy();
  const clienteId = (await cli.json()).id as string;
  const niver = await page.request.post("/v1/clientes", { headers, data: { tipo_pessoa: "PF", nome: `Dona Lucia ${run}`, data_nascimento: "1980" + amanha.slice(4) } });
  expect(niver.ok(), await niver.text()).toBeTruthy();

  // ---- A tela abre e o dock mostra o módulo ----
  await page.goto("/agenda");
  await expect(page.getByRole("heading", { level: 1, name: "Minha agenda" })).toBeVisible();
  await expect(page.getByTestId("agenda-titulo-visao")).toBeVisible();
  await semRolagemLateral(page);
  await verificaLayout(page, { minimo });

  // ---- Criar um compromisso ----
  await (celular ? page.getByTestId("agenda-fab") : page.getByTestId("agenda-novo")).click();
  await expect(page.getByTestId("agenda-form")).toBeVisible();
  await page.getByTestId("agenda-titulo").fill(`Reunião de metas ${run}`);
  await page.getByTestId("agenda-hora").fill("15:00");
  await page.getByTestId("agenda-salvar").click();
  await expect(page.getByTestId("agenda-form")).toBeHidden();
  await expect(page.getByTestId("agenda-item").filter({ hasText: `Reunião de metas ${run}` }).first()).toBeVisible();
  // começa uma semana antes: no sábado o reagendamento vai para ontem, que ficaria fora de [hoje, hoje+7]
  const lista = async () => (await get(`/agenda?de=${somarDias(hoje, -7)}&ate=${somarDias(hoje, 7)}&camadas=meus`)).itens as { id: string; titulo: string; dia: string }[];
  const criado = (await lista()).find((i) => i.titulo === `Reunião de metas ${run}`)!;
  expect(criado.dia).toBe(hoje);

  // ---- Detalhe e reagendar ----
  await page.getByTestId("agenda-item").filter({ hasText: `Reunião de metas ${run}` }).first().click();
  await expect(page.getByTestId("agenda-detalhe")).toContainText(`Reunião de metas ${run}`);
  if (toque || celular) {
    // no toque o reagendamento é pelo «Editar»
    await page.getByTestId("agenda-editar").click();
    await page.getByTestId("agenda-dia").fill(amanha);
    await page.getByTestId("agenda-salvar").click();
    await expect(page.getByTestId("agenda-form")).toBeHidden();
  } else {
    await page.getByRole("button", { name: "Fechar" }).first().click();
    const chip = page.getByTestId("agenda-item").filter({ hasText: `Reunião de metas ${run}` }).first();
    // arrasta para outra coluna da semana (a de amanhã; no sábado, a de ontem)
    const alvoDia = new Date(hoje + "T12:00:00Z").getUTCDay() === 6 ? somarDias(hoje, -1) : amanha;
    const coluna = page.locator(`.ag-col[data-dia="${alvoDia}"]`);
    await chip.scrollIntoViewIfNeeded();
    const a = (await chip.boundingBox())!;
    const c = (await coluna.boundingBox())!;
    await page.mouse.move(a.x + a.width / 2, a.y + 8);
    await page.mouse.down();
    await page.mouse.move(c.x + c.width / 2, a.y + 8, { steps: 10 });
    await page.mouse.up();
    await expect(page.getByText(/Reagendado para/)).toBeVisible();
    const depois = (await lista()).find((i) => i.id === criado.id)!;
    expect(depois.dia).toBe(alvoDia);
    await page.getByRole("button", { name: "Desfazer" }).click();
    await expect.poll(async () => (await lista()).find((i) => i.id === criado.id)!.dia).toBe(hoje);
    return await camadasERetorno();
  }
  await expect.poll(async () => (await lista()).find((i) => i.id === criado.id)!.dia).toBe(amanha);
  return await camadasERetorno();

  // A folha «Camadas» entra deslizando; sob carga a checagem de «estável» do Playwright vê dois quadros iguais antes da animação andar e o
  // clique cai onde o checkbox já não está (setChecked: «did not change its state», CI do lote 34). Espera a entrada assentar antes de clicar.
  async function abrirCamadas() {
    await page.getByTestId("agenda-filtros").click();
    await expect(page.getByRole("dialog", { name: "Camadas e calendário" })).toBeVisible();
    await assentar(page);
  }

  async function camadasERetorno() {
    // ---- Camadas do sistema: o aniversário de amanhã vem da camada «Aniversários»; desligar a camada o esconde ----
    await page.getByTestId("agenda-visao-lista").click();
    await expect(page.getByTestId("agenda-lista")).toBeVisible();
    const aniv = page.getByTestId("agenda-item").filter({ hasText: `Dona Lucia ${run}` });
    await expect(aniv.first()).toBeVisible();
    await expect(aniv.first()).toHaveAttribute("data-camada", "aniversarios");
    if (celular || toque) await abrirCamadas();
    await page.getByTestId("agenda-camada-aniversarios").setChecked(false);
    if (celular || toque) await page.keyboard.press("Escape");
    await expect(aniv).toHaveCount(0);
    if (celular || toque) await abrirCamadas();
    await page.getByTestId("agenda-camada-aniversarios").setChecked(true);
    if (celular || toque) await page.keyboard.press("Escape");
    await expect(aniv.first()).toBeVisible();
    // item do sistema: só leitura, abre o registro de origem
    await aniv.first().click();
    await expect(page.getByTestId("agenda-detalhe")).toContainText("somente leitura");
    await expect(page.getByTestId("agenda-abrir-origem")).toBeVisible();
    await expect(page.getByTestId("agenda-excluir")).toHaveCount(0);
    await page.getByRole("button", { name: "Fechar" }).first().click();

    // ---- Agendar retorno pela ficha do cliente ----
    await page.goto(`/cadastros/clientes/${clienteId}`);
    await acaoDaFicha(page, page.getByTestId("agendar-retorno"), "Agendar retorno");
    await expect(page.getByTestId("agenda-form")).toBeVisible();
    await expect(page.getByTestId("agenda-titulo")).toHaveValue(new RegExp(`Retornar para Mercadinho Azul ${run}`));
    await page.getByTestId("agenda-salvar").click();
    await expect(page.getByTestId("agenda-form")).toBeHidden();
    const retornos = (await get(`/agenda?de=${hoje}&ate=${somarDias(hoje, 10)}&abertos=true&tipos=retorno&camadas=meus`)).itens as { titulo: string; pessoa_id: string; origem_tipo: string }[];
    expect(retornos).toHaveLength(1);
    expect(retornos[0]!.pessoa_id).toBe(clienteId);
    expect(retornos[0]!.origem_tipo).toBe("pessoa");

    // ---- Agenda › Retornos: o item aparece, abre e conclui com o resultado ----
    await page.goto("/agenda/retornos");
    await expect(page.getByRole("heading", { level: 1, name: "Retornos" })).toBeVisible();
    const linha = page.getByTestId("agenda-item").filter({ hasText: `Mercadinho Azul ${run}` });
    await expect(linha).toHaveCount(1);
    await linha.click();
    await page.getByTestId("agenda-concluir").click();
    await page.getByTestId("agenda-resultado").fill("Ligou, pediu orçamento");
    await page.getByTestId("agenda-concluir").click();
    await expect(page.getByText("Concluído").first()).toBeVisible();
    await expect(page.getByTestId("agenda-abertos")).toHaveCount(0);
    await semRolagemLateral(page);
    await verificaLayout(page, { minimo });
  }
});
