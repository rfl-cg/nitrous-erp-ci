// TEMPORÁRIO (CEL-02): capturas do que mudou depois da revisão. Não fica no branch. Falha de propósito no fim para o relatório subir.
import { expect, test } from "@playwright/test";
import { usarServidorDeDesenvolvimento } from "./helpers/ambiente";
import { assentar, fecharFolha } from "./helpers/esperas";
import { aplicarTema, TEMAS } from "./helpers/layout";
import { simularCamera } from "./helpers/leitor";
import { TEMPO } from "./helpers/tempos";

usarServidorDeDesenvolvimento(test);

test("capturas dos moldes depois da revisão", async ({ page }, info) => {
  test.setTimeout(TEMPO.varredura);
  await page.addInitScript(simularCamera);
  const foto = async (nome: string) => {
    for (const tema of TEMAS) {
      await aplicarTema(page, tema);
      await assentar(page);
      await info.attach(`${nome}-${tema}`, { body: await page.screenshot({ scale: "css" }), contentType: "image/png" });
    }
    await aplicarTema(page, "light");
  };
  const ir = async (cena: string) => {
    await page.goto("about:blank");
    await page.goto(`/moldes-celular.html#/${cena}`);
    await page.locator("h1").first().waitFor({ timeout: 30_000 });
  };
  const rodape = page.getByTestId("rodape-tarefa");
  const dobrarTexto = () =>
    page.evaluate(() => {
      const medidas = [...document.querySelectorAll<HTMLElement>("body *")].map((el) => [el, parseFloat(getComputedStyle(el).fontSize)] as const);
      for (const [el, px] of medidas) el.style.fontSize = `${px * 2}px`;
    });

  await ir("carteira");
  await foto("carteira");
  await page.getByRole("listbox", { name: "Índice alfabético" }).getByRole("option", { name: "Letra M" }).click();
  await foto("carteira-letra-m");
  await dobrarTexto();
  await foto("texto200-carteira");

  await ir("pedido");
  await foto("pedido-1-catalogo-pendente");
  const produto = page.getByRole("list", { name: "Produtos" }).getByRole("button", { name: /^Sabão em pó/ });
  await produto.click();
  await produto.click();
  await foto("pedido-1-catalogo");
  await rodape.getByRole("button", { name: "Continuar" }).click();
  await page.getByRole("list", { name: "Clientes: A" }).getByRole("button").first().click();
  await foto("pedido-2-cliente");
  await rodape.getByRole("button", { name: "Continuar" }).click();
  await page.getByRole("button", { name: "Boleto" }).click();
  await foto("pedido-3-pagamento");
  await rodape.getByRole("button", { name: "Continuar" }).click();
  await expect(page.getByText("Etapa 4 de 4 · Revisão")).toBeVisible();
  await foto("pedido-4-revisao");
  await dobrarTexto();
  await foto("texto200-pedido-revisao");
  await page.getByRole("button", { name: "Itens do pedido (2)" }).click();
  const folha = page.getByRole("dialog", { name: "Itens do pedido" });
  await foto("pedido-folha-itens");
  await folha.getByRole("button", { name: /^Excluir Sabão/ }).click();
  await fecharFolha(page, () => folha.getByRole("button", { name: "Fechar", exact: true }).click());
  await foto("pedido-4-sem-itens");

  await ir("pedido");
  await produto.click();
  await rodape.getByRole("button", { name: "Continuar" }).click();
  await page.getByRole("list", { name: "Clientes: A" }).getByRole("button").first().click();
  await rodape.getByRole("button", { name: "Continuar" }).click();
  await page.getByRole("button", { name: "Pix" }).click();
  await rodape.getByRole("button", { name: "Continuar" }).click();
  await rodape.getByRole("button", { name: "Enviar pedido" }).click();
  await expect(rodape.getByRole("button", { name: "Enviando…" })).toBeVisible();
  await foto("pedido-enviando");
  await expect(page.getByRole("heading", { level: 1, name: "Pedido enviado" })).toBeVisible();
  await foto("pedido-enviado");

  await ir("ficha");
  await foto("ficha-duas-acoes");
  await page.getByRole("button", { name: "Mais ações" }).click();
  await foto("ficha-mais-acoes");
  await ir("ficha");
  const titulo = page.getByRole("button", { name: "Ver o título completo" });
  if (await titulo.count()) {
    await titulo.click();
    await foto("ficha-titulo-inteiro");
  }
  await ir("ficha");
  await dobrarTexto();
  await foto("texto200-ficha");

  await ir("lista");
  await foto("lista-pilulas");

  await ir("formulario");
  await page.setViewportSize({ width: page.viewportSize()!.width, height: 520 });
  await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight));
  await foto("formulario-abas-presas");
  await page.setViewportSize({ width: page.viewportSize()!.width, height: info.project.use.viewport!.height });

  await ir("estados");
  await page.getByRole("combobox", { name: "Estado" }).selectOption("gravando");
  await foto("estado-salvando");

  await ir("leitor?compacto=1");
  await expect(page.getByTestId("cel-leitor")).toHaveAttribute("data-fase", "lendo");
  await foto("leitor-compacto");
  await page.addInitScript(() => ((window as unknown as { __camera: string }).__camera = "negada"));
  await ir("leitor");
  await expect(page.getByTestId("cel-leitor-sem-camera")).toBeVisible();
  await foto("leitor-camera-bloqueada");

  expect("capturas prontas").toBe("falha de propósito: o relatório com as imagens só sobe quando há falha");
});
