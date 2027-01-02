// CEL-11: a resposta do recebimento se perde depois de o servidor gravar (rede do depósito). Tocar de novo não grava outra
// entrada: a mesma Idempotency-Key leva o mesmo corpo, mesmo com a tela já atualizada. Roda no computador e nos perfis de toque.
import { expect, test } from "@playwright/test";
import { DIA_FISCAL, MEIO_DIA_FISCAL } from "./datas";
import { API_BASE as base } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

const PNG_1X1 = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==", "base64");

test("recebimento com resposta perdida: o reenvio não duplica a entrada", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { email, get, post } = await empresaPorApi(request, { prefixo: "cel11reenvio", empresa: "Reenvio E2E", nome: "Dono Reenvio", base }, info);
  const lojas = await get("/lojas");
  const unidades = await get("/unidades");
  const produto = (nome: string) =>
    post("/produtos", { nome, unidade_id: unidades[0].id, custo: "10,00", despesas_acessorias: "0", lojas: [{ loja_id: lojas[0].id, minimo: "0", maximo: "0", atual: "0" }] });
  const cola = await produto("Cola branca 1 kg");
  const fita = await produto("Fita adesiva 45 m");
  const forn = await post("/fornecedores", { tipo_pessoa: "PJ", nome: "Atacado Reenvio", razao_social: "Atacado Reenvio Ltda", documento: "04221987000125", email: "reenvio@nitrous.test" });
  const sits = await get("/situacoes-compra");
  const comprar = () =>
    post("/compras-produtos", { fornecedor_id: forn.id, data_emissao: DIA_FISCAL, situacao_id: sits[0].id, itens: [
      { item_id: cola.id, quantidade: "5", custo_unit: "5,00" },
      { item_id: fita.id, quantidade: "10", custo_unit: "2,00" },
    ] });
  const saldo = async (id: string) => Number((await get(`/produtos/${id}`)).lojas[0].atual);
  const celular = perfil(info).celular;

  await entrar(page, email, { exato: true, aguardarSaida: true });
  await page.clock.setFixedTime(MEIO_DIA_FISCAL);

  // Recebe `quantidades`, derruba a resposta do primeiro envio depois de o servidor gravar e envia de novo. `mexerEm`: antes do
  // reenvio, informa e apaga a quantidade de outra linha, o que não é outra entrada.
  const receberComRespostaPerdida = async (compraId: string, quantidades: Record<string, string>, mexerEm?: string) => {
    const envios: { chave: string; corpo: string }[] = [];
    const rota = `**/v1/compras-produtos/${compraId}/recebimentos`;
    await page.route(rota, async (r) => {
      const req = r.request();
      if (req.method() !== "POST") return r.fallback();
      envios.push({ chave: req.headers()["idempotency-key"] ?? "", corpo: req.postData() ?? "" });
      if (envios.length > 1) return r.fallback();
      expect((await r.fetch()).status()).toBe(201);
      await r.abort("connectionreset");
    });

    await page.goto(`/estoque/compras-produtos?compra=${compraId}`);
    await page.getByTestId("receber-compra").click();
    const tela = page.getByRole("dialog", { name: /Receber mercadoria/ });
    for (const [nome, q] of Object.entries(quantidades)) await tela.getByLabel(`Quantidade recebida de ${nome}`).fill(q);
    if (celular) await page.getByTestId("conferir-itens").click();
    const atualizada = page.waitForResponse((r) => r.request().method() === "GET" && r.url().endsWith(`/v1/compras-produtos/${compraId}/recebimento`));
    await page.getByTestId("confirmar-recebimento").click();
    await atualizada;

    await expect(page.getByTestId("recebimento-sem-resposta")).toBeVisible();
    expect((await get(`/compras-produtos/${compraId}/recebimentos`)).length).toBe(1);
    // a tela já mostra o que o servidor gravou (a primeira linha completa), e o reenvio continua disponível
    if (celular) await expect(tela.getByTestId("divergencia-1")).toHaveCount(0);
    else await expect(tela).toContainText("já recebido");
    if (mexerEm) {
      if (celular) {
        await page.getByTestId("voltar-contagem").click();
        await tela.getByRole("button", { name: `Mais ${mexerEm}`, exact: true }).click();
        await expect(tela.getByLabel(`Quantidade recebida de ${mexerEm}`)).toHaveValue("1");
        await expect(page.getByTestId("recebimento-sem-resposta")).toHaveCount(0);
        await tela.getByRole("button", { name: `Menos ${mexerEm}`, exact: true }).click();
      } else {
        await tela.getByLabel(`Quantidade recebida de ${mexerEm}`).fill("1");
        await expect(page.getByTestId("recebimento-sem-resposta")).toHaveCount(0);
        await tela.getByLabel(`Quantidade recebida de ${mexerEm}`).fill("");
      }
      await expect(page.getByTestId("recebimento-sem-resposta")).toBeVisible();
      if (celular) await page.getByTestId("conferir-itens").click();
    }
    const reenviar = page.getByTestId("confirmar-recebimento");
    await expect(reenviar).toBeEnabled();
    await expect(reenviar).not.toHaveAttribute("aria-disabled", "true");
    await reenviar.click();

    await expect(page.getByTestId("recebimento-feito")).toContainText("registrado");
    await page.getByTestId("recebimento-fechar").click();
    await page.unroute(rota);
    expect(envios).toHaveLength(2);
    expect(envios[0].chave).not.toBe("");
    expect(envios[1]).toEqual(envios[0]);
    expect((await get(`/compras-produtos/${compraId}/recebimentos`)).length).toBe(1);
  };

  // Uma linha completa e outra parcial: a linha completa sairia do corpo montado depois da atualização
  const compra1 = await comprar();
  await receberComRespostaPerdida(compra1.id, { "Cola branca 1 kg": "5", "Fita adesiva 45 m": "4" });
  expect(await saldo(cola.id)).toBe(5);
  expect(await saldo(fita.id)).toBe(4);

  // Só uma linha, completa: depois da atualização nada fica selecionado, e o reenvio ainda confirma a entrada
  const compra2 = await comprar();
  await receberComRespostaPerdida(compra2.id, { "Cola branca 1 kg": "5" }, "Fita adesiva 45 m");
  expect(await saldo(cola.id)).toBe(10);
  expect(await saldo(fita.id)).toBe(4);

  // A compra inteira: não sobra o que reenviar, e o aviso manda conferir em vez de enviar de novo
  const compra3 = await comprar();
  const rota3 = `**/v1/compras-produtos/${compra3.id}/recebimentos`;
  await page.route(rota3, async (r) => {
    if (r.request().method() !== "POST") return r.fallback();
    expect((await r.fetch()).status()).toBe(201);
    await r.abort("connectionreset");
  });
  await page.goto(`/estoque/compras-produtos?compra=${compra3.id}`);
  await page.getByTestId("receber-compra").click();
  const tela = page.getByRole("dialog", { name: /Receber mercadoria/ });
  await tela.getByLabel("Quantidade recebida de Cola branca 1 kg").fill("5");
  await tela.getByLabel("Quantidade recebida de Fita adesiva 45 m").fill("10");
  if (celular) {
    await page.getByTestId("conferir-itens").click();
    await tela.getByTestId("foto-avaria-input").setInputFiles({ name: "caixa-amassada.png", mimeType: "image/png", buffer: PNG_1X1 });
    await expect(tela.getByTestId("lista-fotos-avaria")).toContainText("caixa-amassada.png");
  }
  await page.getByTestId("confirmar-recebimento").click();
  const semResposta = page.getByTestId("recebimento-sem-resposta");
  await expect(semResposta).toContainText("Confira em «Recebimentos»");
  await expect(semResposta).not.toContainText("Envie novamente");
  if (celular) await expect(semResposta).toContainText("As fotos de avaria não foram anexadas.");
  await expect(page.getByTestId("confirmar-recebimento")).toHaveCount(0);
  expect((await get(`/compras-produtos/${compra3.id}/recebimentos`)).length).toBe(1);
  expect(await saldo(cola.id)).toBe(15);
  expect(await saldo(fita.id)).toBe(14);
});
