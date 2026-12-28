import { expect, test } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { escolherOpcaoToque } from "./helpers/campos";
import { fazerDepois } from "./helpers/primeiro-acesso";
import { entrar, SENHA } from "./helpers/empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";

// UX-75: clicar no título de um campo (ou no texto do que já foi escolhido) não aperta nenhum botão de dentro dele. Antes, o
// `<label>` do `Field` acionava o primeiro botão: no Financeiro apagava o fornecedor escolhido; na Agenda marcava ou desmarcava
// um colega. Campo de um controle só continua como antes: o título leva o foco à caixa, liga o interruptor e a caixa de marcar
// e, no toque, abre a folha da busca. Roda no computador e nos perfis de toque.

const run = Date.now().toString(36);

test("clicar no título do campo não aperta botão: fornecedor escolhido e agenda da equipe ficam como estavam", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.medio);
  const toque = !!info.project.use.hasTouch;
  const celular = toque && (info.project.use.viewport?.width ?? 1280) < 768;
  const sufixo = `${run}.${info.project.name}`;
  const { email, get, post } = await empresaPorApi(request, { prefixo: "rotulo", empresa: `Rotulo E2E ${sufixo}`, nome: "Dono Rotulo", base }, info);
  const lojas = await get("/lojas");
  const grupo = (await post("/grupos-acesso", { nome: "Equipe rotulo", permissoes: ["agenda.ver", "agenda.editar"] })).id as string;
  await post("/funcionarios", {
    nome: "Colega Rotulo",
    email: `colega.rotulo.${sufixo}@nitrous.test`,
    lojas: [lojas[0].id],
    horario: { entrada: "00:00", inicio_almoco: "12:00", fim_almoco: "12:00", saida: "23:59", dias: [0, 1, 2, 3, 4, 5, 6] },
    acesso: { permitir: true, grupo_id: grupo, senha: SENHA },
  });
  const fornecedor = `Fornecedor Rotulo ${sufixo.slice(0, 8)}`;
  await post("/fornecedores", { tipo_pessoa: "PJ", nome: fornecedor, razao_social: `${fornecedor} Ltda`, documento: "04221987000125", email: "forn@nitrous.test" });

  await entrar(page, email, { exato: true, aguardarSaida: true });
  await fazerDepois(page);

  // ---- Financeiro: o nome escolhido, com o «X» que desfaz ----
  await page.goto("/financeiro/adiantamentos");
  await escolherOpcaoToque(page, toque, "Buscar fornecedor", fornecedor.slice(0, 14), fornecedor);
  const campo = page.getByRole("group", { name: /^Fornecedor( \*)?$/ }); // o «*» do obrigatório entra no nome
  const trocar = campo.getByRole("button", { name: "Alterar fornecedor", exact: true });
  await expect(trocar).toBeVisible();
  await campo.locator(":scope > span").click();
  await campo.locator(".chip").click({ position: { x: 12, y: 12 } }); // no texto, longe do «X»
  await expect(campo).toContainText(fornecedor);
  await expect(trocar).toBeVisible();
  await trocar.click(); // o botão segue desfazendo
  await expect(campo).not.toContainText(fornecedor);

  // ---- Agenda: campos só de botões ----
  await page.goto("/agenda");
  await page.getByTestId("agenda-visao-lista").click();
  await (celular ? page.getByTestId("agenda-fab") : page.getByTestId("agenda-novo")).click();
  const form = page.getByTestId("agenda-form");
  await expect(form).toBeVisible();
  /** O título do campo (o `<span>` de cima), e não um texto igual dentro dele. */
  const titulo = (nome: string) => form.locator(".f > span").filter({ hasText: new RegExp(`^${nome}$`) });
  const equipe = form.getByTestId("agenda-equipe-seletor");
  const marcados = equipe.locator('[aria-pressed="true"]');

  await page.getByTestId("agenda-tipo-compromisso").click();
  await expect(equipe).toBeVisible();
  await titulo("Convidar").click();
  await expect(marcados).toHaveCount(0);
  await equipe.getByRole("button", { name: "Colega Rotulo" }).click();
  await expect(marcados).toHaveCount(1);
  await page.getByTestId("agenda-ocupacao").click(); // a faixa «Ocupado»
  await titulo("Convidar").click();
  await expect(marcados).toHaveCount(1);

  // «Data e horário»: o título segue ligando e desligando «O dia todo» (um controle só)
  const diaTodo = page.getByTestId("agenda-dia-todo");
  await expect(diaTodo).not.toBeChecked();
  await titulo("Data e horário").click();
  await expect(diaTodo).toBeChecked();
  await titulo("Data e horário").click();
  await expect(diaTodo).not.toBeChecked();

  // «Repetir»: o título não volta a opção para a primeira
  await page.getByTestId("agenda-repetir-WEEKLY").click();
  await titulo("Repetir").click();
  await expect(page.getByTestId("agenda-repetir-WEEKLY")).toHaveAttribute("aria-pressed", "true");

  // «Atribuir a»: o título não marca «Ninguém»
  await page.getByTestId("agenda-tipo-tarefa").click();
  await equipe.getByRole("button", { name: "Colega Rotulo" }).click();
  await titulo("Atribuir a").click();
  await expect(equipe.getByRole("button", { name: "Colega Rotulo" })).toHaveAttribute("aria-pressed", "true");
  await expect(page.getByTestId("agenda-equipe-ninguem")).toHaveAttribute("aria-pressed", "false");

  // campo de um controle só: o título continua levando o foco à caixa
  await titulo("Título").click();
  await expect(page.getByTestId("agenda-titulo")).toBeFocused();
  // na busca: no computador o título leva o foco à caixa; no toque abre a folha
  await page.getByTestId("agenda-tipo-retorno").click();
  await titulo("Cliente").click();
  if (toque) await expect(page.getByRole("dialog", { name: "Cliente do retorno" })).toBeVisible();
  else await expect(page.getByRole("textbox", { name: "Cliente do retorno" })).toBeFocused();

  // interruptor: o título segue ligando e desligando
  await page.goto("/configuracoes/condicoes-pagamento/nova");
  const padrao = page.getByRole("switch", { name: "Padrão da empresa" });
  await expect(padrao).toHaveAttribute("aria-checked", "false");
  await page.locator(".f > span").filter({ hasText: /^Padrão da empresa$/ }).click();
  await expect(padrao).toHaveAttribute("aria-checked", "true");
});
