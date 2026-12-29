import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { expect, test } from "@playwright/test";
import { verificaLayout, semRolagemLateral } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { API_BASE as base } from "./helpers/ambiente";

// YT-05: pacote do contador. A janela abre pela lista do Fiscal (botão no computador, «Mais ações» no toque),
// tem três abas (gerar, envio automático, histórico) e cabe em todos os tamanhos. Roda no computador e nos perfis de toque.
// O conteúdo do ZIP (por mês e loja, eventos, e-mail e envio automático) é coberto pelos testes de Go.

test("pacote do contador: abrir, mês sem notas, envio automático salvo e histórico vazio", async ({ page, request }, info) => {
  const { email, get, put } = await empresaPorApi(request, { prefixo: "pacote", empresa: "Pacote E2E", nome: "Operador Pacote", base }, info);

  await entrar(page, email, { exato: true, titulo: "Operador" });

  await page.goto("/fiscal/nfe");
  await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
  // computador: botão no cabeçalho; tablet e celular: dentro de «Mais ações»
  if (!perfil(info).toque) {
    await page.getByTestId("abrir-pacote-contador").click();
  } else {
    await expect(page.getByTestId("abrir-pacote-contador")).toHaveCount(0);
    await page.getByRole("button", { name: /Mais ações/ }).click();
    await page.getByTestId("abrir-pacote-contador-menu").click();
  }
  const janela = page.getByRole("dialog", { name: "Pacote do contador" });
  await expect(janela).toBeVisible();
  const minimo = perfil(info).toque ? 44 : 0;

  // Gerar: o mês anterior já vem escolhido, com as lojas e o conteúdo; sem notas, o botão fica desligado
  await expect(janela.getByTestId("pacote-mes")).toBeVisible();
  await expect(janela.getByTestId("pacote-vazio")).toBeVisible();
  await expect(janela.getByTestId("pacote-baixar")).toBeDisabled();
  await expect(janela.getByTestId("pacote-ir-email")).toBeDisabled();
  await expect(janela.getByTestId("pacote-todas-lojas")).toBeChecked();
  await verificaLayout(page, { minimo, formularios: true });

  // Envio automático: e-mail incompleto é recusado; salvo, volta do servidor com o próximo envio
  await janela.getByRole("tab", { name: "Envio automático" }).click();
  await janela.getByRole("switch", { name: "Enviar o pacote todo mês" }).click();
  await janela.getByTestId("pacote-auto-email").fill("contador@escritorio");
  await janela.getByTestId("pacote-salvar-auto").click();
  await expect(janela.getByText("Informe um e-mail completo, como nome@empresa.com.br.")).toBeVisible();
  await janela.getByTestId("pacote-auto-email").fill("contador@escritorio.nitrous.test");
  await janela.getByTestId("pacote-dia").selectOption("10");
  await janela.getByTestId("pacote-salvar-auto").click();
  await expect(page.getByText(/Envio automático salvo\. Próximo:/)).toBeVisible();
  await expect(janela.getByTestId("pacote-proximo")).toContainText("Próximo envio: 10 de");
  await verificaLayout(page, { minimo, formularios: true });

  // a configuração volta do servidor ao recarregar
  await page.reload();
  if (!perfil(info).toque) await page.getByTestId("abrir-pacote-contador").click();
  else {
    await page.getByRole("button", { name: /Mais ações/ }).click();
    await page.getByTestId("abrir-pacote-contador-menu").click();
  }
  const de_novo = page.getByRole("dialog", { name: "Pacote do contador" });
  await de_novo.getByRole("tab", { name: "Envio automático" }).click();
  await expect(de_novo.getByRole("switch", { name: "Enviar o pacote todo mês" })).toHaveAttribute("aria-checked", "true");
  await expect(de_novo.getByTestId("pacote-auto-email")).toHaveValue("contador@escritorio.nitrous.test");

  // cópia gravada com outro endereço: salvar sem tocar na caixa mantém; desmarcar tira
  const copia = "socio@escritorio.nitrous.test";
  const config = async () => (await get("/fiscal/pacote-contador/config")) as { copia_para: string; dia: number };
  await put("/fiscal/pacote-contador/config", { ativo: true, dia: 10, email: "contador@escritorio.nitrous.test", copia_para: copia, loja_ids: [] });
  await page.reload();
  if (!perfil(info).toque) await page.getByTestId("abrir-pacote-contador").click();
  else {
    await page.getByRole("button", { name: /Mais ações/ }).click();
    await page.getByTestId("abrir-pacote-contador-menu").click();
  }
  await de_novo.getByRole("tab", { name: "Envio automático" }).click();
  const caixa = de_novo.getByRole("checkbox", { name: `Enviar uma cópia para ${copia}` });
  await expect(caixa).toBeChecked();
  await de_novo.getByTestId("pacote-dia").selectOption("11");
  await de_novo.getByTestId("pacote-salvar-auto").click();
  await expect.poll(async () => (await config()).dia).toBe(11);
  expect((await config()).copia_para).toBe(copia);
  await caixa.uncheck();
  await de_novo.getByTestId("pacote-salvar-auto").click();
  await expect.poll(async () => (await config()).copia_para).toBe("");

  // Histórico vazio, com o caminho para gerar o primeiro pacote
  await de_novo.getByRole("tab", { name: "Histórico" }).click();
  await expect(de_novo.getByTestId("pacote-hist-vazio")).toBeVisible();
  await verificaLayout(page, { minimo, formularios: true });
  await de_novo.getByRole("button", { name: "Gerar o primeiro pacote" }).click();
  await expect(de_novo.getByTestId("pacote-mes")).toBeVisible();

  // sem rolagem lateral e fecha pelo Esc
  await semRolagemLateral(page);
  await page.keyboard.press("Escape");
  await expect(de_novo).toHaveCount(0);
});
