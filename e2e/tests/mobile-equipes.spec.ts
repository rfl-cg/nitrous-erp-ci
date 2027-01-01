import { provarPergunta } from "./helpers/acesso";
import { expect, test, type Page } from "@playwright/test";
import { API_BASE as base } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { semRolagemLateral } from "./helpers/layout";

// PERM-04: Configurações › Equipes. Árvore de equipes, supervisores e integrantes. Roda no computador e nos perfis de toque (o nome
// mobile-*.spec.ts liga todos): o computador também arrasta; em qualquer aparelho «Mover para…» faz o mesmo sem arrastar nem passar o mouse.
// O que decide se há arrastar é a tela (o atributo draggable das linhas), não o nome do perfil.

type EquipeApi = { id: string; nome: string; pai_id: string | null; supervisores: { nome: string }[] };

const no = (page: Page, nome: string) => page.locator(`[data-testid="equipe-no"][data-nome="${nome}"]`);
const abrir = (page: Page, nome: string) => no(page, nome).getByTestId("equipe-abrir").click();

/** Em toque, abrir uma equipe abre o painel numa folha por cima da tela; fecha para voltar à árvore. */
async function fecharFolha(page: Page) {
  const fechar = page.getByRole("button", { name: "Fechar", exact: true });
  if (await fechar.count()) await fechar.last().click();
}

test("equipes: criar, mover para…, arrastar, supervisor, ciclo recusado e excluir", async ({ page, request }, info) => {
  const { email, get, post } = await empresaPorApi(request, { prefixo: "equipes", empresa: "Equipes E2E", nome: "Operador Equipes", base }, info);
  const lista = async () => (await get("/equipes")) as EquipeApi[];
  const de = async (nome: string) => (await lista()).find((e) => e.nome === nome)!;

  await entrar(page, email, { exato: true, titulo: "Operador" });
  await page.goto("/configuracoes/equipes");
  await expect(page.getByRole("heading", { level: 1, name: "Equipes" })).toBeVisible();
  await expect(page.getByText("Nenhuma equipe ainda")).toBeVisible();
  await semRolagemLateral(page);

  // criar a primeira pela tela
  await page.getByTestId("equipe-nova").click();
  await page.getByTestId("equipe-nome").fill("Norte");
  await page.getByTestId("equipe-salvar").click();
  await expect(page.getByText("Equipe criada.")).toBeVisible();
  await fecharFolha(page);
  await expect(no(page, "Norte")).toBeVisible();
  await semRolagemLateral(page);

  // o resto da árvore pela API: Norte › Rota 1 e Sul
  const norte = await de("Norte");
  await post("/equipes", { nome: "Rota 1", pai_id: norte.id });
  await post("/equipes", { nome: "Sul" });
  await page.reload();
  for (const nome of ["Norte", "Rota 1", "Sul"]) await expect(no(page, nome)).toBeVisible();
  await semRolagemLateral(page);

  // nome repetido (sem olhar maiúsculas): erro no campo, a janela continua aberta
  await page.getByTestId("equipe-nova").click();
  await page.getByTestId("equipe-nome").fill("sul");
  await page.getByTestId("equipe-salvar").click();
  await expect(page.getByText("Já existe uma equipe com este nome.")).toBeVisible();
  await page.getByRole("button", { name: "Fechar", exact: true }).last().click();

  // «Mover para…»: o destino não oferece a própria equipe nem as de baixo (ciclo)
  await page.getByRole("button", { name: "Mover Norte para…" }).click();
  const destino = page.getByRole("combobox", { name: "Equipe de destino" });
  await expect(destino).toBeVisible();
  await expect(destino.locator("option", { hasText: "Sul" })).toHaveCount(1);
  await expect(destino.locator("option", { hasText: "Rota 1" })).toHaveCount(0);
  await expect(destino.locator("option", { hasText: "Norte" })).toHaveCount(0);
  await page.getByRole("button", { name: "Fechar", exact: true }).last().click();

  // «Mover para…»: Rota 1 vai para dentro do Sul
  await page.getByRole("button", { name: "Mover Rota 1 para…" }).click();
  await page.getByRole("combobox", { name: "Equipe de destino" }).selectOption({ label: "Sul" });
  await page.getByTestId("equipe-mover-confirmar").click();
  await expect(page.getByText("Rota 1 agora está em Sul.")).toBeVisible();
  expect((await de("Rota 1")).pai_id).toBe((await de("Sul")).id);
  await semRolagemLateral(page);

  // arrastar (só onde a tela arrasta): de volta para o Norte, depois para o primeiro nível; soltar sobre uma descendente não faz nada
  const arrasta = (await no(page, "Rota 1").getAttribute("draggable")) === "true";
  if (arrasta) {
    await no(page, "Rota 1").dragTo(no(page, "Norte"));
    await expect(page.getByText("Rota 1 agora está em Norte.")).toBeVisible();
    expect((await de("Rota 1")).pai_id).toBe(norte.id);
    await no(page, "Norte").dragTo(no(page, "Rota 1"));
    expect((await de("Norte")).pai_id).toBeNull();
    await no(page, "Rota 1").dragTo(page.getByTestId("equipe-raiz"));
    await expect(page.getByText("Rota 1 foi movida para o primeiro nível.")).toBeVisible();
    expect((await de("Rota 1")).pai_id).toBeNull();
    // o arrastar deixou Rota 1 solta; volta para o Norte (como no toque), senão ele não teria subequipe e o excluir abaixo passaria
    await page.getByRole("button", { name: "Mover Rota 1 para…" }).click();
    await page.getByRole("combobox", { name: "Equipe de destino" }).selectOption({ label: "Norte" });
    await page.getByTestId("equipe-mover-confirmar").click();
    // o aviso do arrasto, com o mesmo texto, ainda pode estar na tela: a API é que diz quando gravou
    await expect(page.getByText("Rota 1 agora está em Norte.").last()).toBeVisible();
    await expect.poll(async () => (await de("Rota 1")).pai_id).toBe(norte.id);
  } else {
    await expect(page.getByTestId("equipe-raiz")).toHaveCount(0);
    await page.getByRole("button", { name: "Mover Rota 1 para…" }).click();
    await page.getByRole("combobox", { name: "Equipe de destino" }).selectOption({ label: "Norte" });
    await page.getByTestId("equipe-mover-confirmar").click();
    await expect(page.getByText("Rota 1 agora está em Norte.")).toBeVisible();
    expect((await de("Rota 1")).pai_id).toBe(norte.id);
  }

  // supervisor: a própria pessoa entra como supervisora do Norte; a árvore mostra e a lista de supervisores também
  await abrir(page, "Norte");
  await page.getByTestId("equipe-papel").selectOption("supervisor");
  await page.getByTestId("equipe-pessoa").selectOption({ index: 1 });
  await provarPergunta(page, () => page.getByTestId("equipe-adicionar").click(), "Alterar acesso", () => lista());
  await expect(page.getByText("Supervisor adicionado.")).toBeVisible();
  await expect(page.getByRole("region", { name: "Supervisores" }).getByTestId("equipe-integrante")).toHaveCount(1);
  expect((await de("Norte")).supervisores).toHaveLength(1);
  await semRolagemLateral(page);
  await fecharFolha(page);
  await expect(no(page, "Norte")).toContainText("Supervisão: ");

  // excluir: com subequipe recusa; sem, apaga
  await abrir(page, "Norte");
  await page.getByRole("button", { name: "Excluir", exact: true }).click();
  await page.getByRole("button", { name: "Excluir", exact: true }).last().click();
  await expect(page.getByText("Esta equipe tem subequipes. Mova ou exclua as subequipes antes.")).toBeVisible();
  expect((await lista()).map((e) => e.nome)).toContain("Norte");
  await fecharFolha(page);
  await abrir(page, "Sul");
  await page.getByRole("button", { name: "Excluir", exact: true }).click();
  await page.getByRole("button", { name: "Excluir", exact: true }).last().click();
  await expect(page.getByText("Equipe excluída.")).toBeVisible();
  expect((await lista()).map((e) => e.nome)).not.toContain("Sul");
});
