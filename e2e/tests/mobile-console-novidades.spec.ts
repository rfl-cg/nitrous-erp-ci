import { expect, test, type Page } from "@playwright/test";
import { cadastrar, conferirLayout, criarDono, entrarComToken, irPara } from "./helpers/console";
import { aplicarTema } from "./helpers/layout";
import { encerrarPesquisaAtiva } from "./helpers/novidades";
import { TEMPO } from "./helpers/tempos";
import { travar } from "./helpers/trava";
import { emailUnico } from "./helpers/unico";

// CD-37: console «Avisos e novidades» (rascunho, publicar, retirar; uma pesquisa ativa por vez). Computador e todos os perfis de toque.
const fotografar = async (page: Page, perfil: string, nome: string) => {
  for (const tema of ["light", "dark"]) {
    await aplicarTema(page, tema);
    await page.screenshot({ path: `test-results/telas/cd37-console-${perfil}-${nome}-${tema}.png`, animations: "disabled" });
  }
  await aplicarTema(page, "light");
};

test("o dono publica e retira uma novidade e conduz a pesquisa de satisfação", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const dono = await criarDono(page, request, info);
  const marca = `${info.project.name} ${Date.now().toString(36)}`;
  const empresa = `Alvo das novidades ${marca} Comércio de Materiais de Construção e Acabamentos`;
  await cadastrar(request, empresa, emailUnico("cd37c", info));
  const h = await entrarComToken(page, dono);
  await irPara(page, "Avisos e novidades");
  await expect(page.getByRole("heading", { level: 1, name: "Avisos e novidades" })).toBeVisible();

  const titulo = `Relatório de vendas por vendedor ${marca} com comparação entre períodos e exportação`;
  await page.getByRole("button", { name: "Nova novidade" }).click();
  const janela = page.getByRole("dialog", { name: "Nova novidade" });
  await janela.getByRole("button", { name: "Salvar rascunho" }).click();
  await expect(janela.getByText("Preencha o título e o texto")).toBeVisible();
  await janela.getByLabel("Título").fill(titulo);
  await janela.getByLabel("Texto").fill("Primeira linha.\n<script>alert(1)</script>\n" + "SemEspacos".repeat(30));
  await janela.getByLabel("Destinatários").selectOption("algumas");
  await janela.getByLabel("Buscar empresa para a novidade").fill(marca);
  await janela.getByRole("checkbox", { name: empresa }).check();
  await conferirLayout(page, info, "novidade-formulario");
  await fotografar(page, info.project.name, "formulario");
  await janela.getByRole("button", { name: "Salvar rascunho" }).click();
  await expect(janela).toHaveCount(0);

  const linha = page.getByRole("listitem").filter({ hasText: titulo });
  await expect(linha.getByText("Rascunho", { exact: true })).toBeVisible();
  await linha.getByRole("button", { name: `Publicar novidade: ${titulo}` }).click();
  const publicar = page.getByRole("dialog", { name: "Publicar novidade" });
  await publicar.getByLabel("Motivo").fill("avisar sobre o relatório");
  await publicar.getByRole("button", { name: "Publicar no ERP" }).click();
  await expect(linha.getByText("Publicada", { exact: true })).toBeVisible();
  await expect(linha.getByRole("button", { name: `Editar novidade: ${titulo}` })).toHaveCount(0);
  await conferirLayout(page, info, "novidades");
  await fotografar(page, info.project.name, "lista");
  await linha.getByRole("button", { name: `Retirar novidade: ${titulo}` }).click();
  const retirar = page.getByRole("dialog", { name: "Retirar novidade" });
  await retirar.getByLabel("Motivo").fill("retirada ao fim do teste");
  await retirar.getByRole("button", { name: "Retirar do ERP" }).click();
  await expect(linha.getByText("Retirada", { exact: true })).toBeVisible();

  // pesquisa: só uma ativa por vez na plataforma inteira
  const soltar = await travar("pesquisa", true, info.project.name + "-console");
  try {
    await encerrarPesquisaAtiva(page.request, h);
    await page.getByRole("button", { name: "Pesquisa de satisfação", exact: true }).click();
    const pergunta = `Como você avalia o atendimento do Nitrous ${marca}?`;
    await page.getByRole("button", { name: "Nova pesquisa" }).click();
    const nova = page.getByRole("dialog", { name: "Nova pesquisa" });
    await nova.getByLabel("Pergunta").fill(pergunta);
    await nova.getByLabel("Destinatários").selectOption("algumas");
    await nova.getByLabel("Buscar empresa para a pesquisa").fill(marca);
    await nova.getByRole("checkbox", { name: empresa }).check();
    await nova.getByLabel("Motivo").fill("medir a satisfação");
    await nova.getByRole("button", { name: "Publicar pesquisa" }).click();
    await expect(nova).toHaveCount(0);
    const p = page.getByRole("listitem").filter({ hasText: pergunta });
    await expect(p.getByText("Ativa", { exact: true })).toBeVisible();
    await expect(page.getByRole("button", { name: "Nova pesquisa" })).toBeDisabled();
    await conferirLayout(page, info, "pesquisas");
    await fotografar(page, info.project.name, "pesquisas");
    await p.getByRole("button", { name: `Ver respostas: ${pergunta}` }).click();
    const respostas = page.getByRole("dialog", { name: pergunta });
    await expect(respostas.getByText("Nenhuma resposta", { exact: true })).toBeVisible();
    await respostas.getByRole("button", { name: "Fechar", exact: true }).click();
    await p.getByRole("button", { name: `Encerrar pesquisa: ${pergunta}` }).click();
    const fim = page.getByRole("dialog", { name: "Encerrar pesquisa" });
    await fim.getByLabel("Motivo").fill("fim do período do teste");
    await fim.getByRole("button", { name: "Encerrar pesquisa" }).click();
    await expect(p.getByText("Encerrada", { exact: true })).toBeVisible();
    await expect(page.getByRole("button", { name: "Nova pesquisa" })).toBeEnabled();
  } finally {
    soltar();
  }
});
