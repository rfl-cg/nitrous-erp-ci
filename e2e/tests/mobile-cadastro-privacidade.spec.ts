import { expect, test } from "@playwright/test";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { aplicarTema, verificaLayout } from "./helpers/layout";
import { TEMPO } from "./helpers/tempos";
import { perfil } from "./helpers/perfil";
import { abrirRegistro } from "./helpers/cadastro";

// CAD-02: aba «Privacidade» da ficha (LGPD): relatório de dados em PDF e JSON, anonimização com confirmação forte, em todos os perfis.
test("cadastros: privacidade do titular (relatório e anonimização) em todos os perfis", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const touch = perfil(info).toque;
  const email = emailUnico("cad02", info);
  await cadastrarEmpresa(page, "Privacidade CAD02", email, { nome: "Admin CAD02" });
  const api = await apiLogada(page.request, email);
  const c = await api.post("/clientes", {
    tipo_pessoa: "PF",
    nome: "Joaquim Titular Teste",
    documento: "52998224725",
    email: "joaquim@titular.nitrous.test",
    celular: "(75) 99999-1111",
    enderecos: [{ cep: "44001-000", logradouro: "Rua das Palmeiras", numero: "10", cidade: "Feira de Santana", uf: "BA" }],
  });

  await page.goto(`/cadastros/clientes/${c.id}`);
  await abrirRegistro(page, "Privacidade", "privacidade");
  const painel = page.getByTestId("privacidade");
  await expect(painel).toBeVisible();
  await expect(painel).toContainText("Relatório de dados");
  await page.getByTestId("priv-solicitante").fill("por e-mail");
  for (const [id, ext] of [["priv-pdf", "pdf"], ["priv-json", "json"]] as const) {
    const download = page.waitForEvent("download");
    await page.getByTestId(id).click();
    if (touch && ext === "pdf") {
      // no toque o PDF abre a folha «Imprimir e compartilhar»: o arquivo sai por «Baixar arquivo»
      const folha = page.getByRole("dialog", { name: "Imprimir e compartilhar" });
      await folha.getByRole("button", { name: "Baixar arquivo" }).click();
      await folha.getByRole("button", { name: "Fechar", exact: true }).click();
    }
    expect((await download).suggestedFilename()).toContain(`.${ext}`);
  }
  // o relatório do mesmo dia reaproveita a solicitação (PDF e JSON viram um registro só)
  await expect(painel.locator(".priv-lista li")).toHaveCount(1);
  if (touch) await verificaLayout(page, { minimo: 44, navegacao: ".priv-acoes .btn, .priv-campos input" });
  for (const tema of ["light", "dark"]) {
    await aplicarTema(page, tema);
    await page.screenshot({ path: info.outputPath(`privacidade-${tema}.png`) });
  }

  // anonimizar: o botão só libera com «ANONIMIZAR <código>»
  await page.getByTestId("priv-anonimizar").click();
  const confirmar = page.getByTestId("priv-confirmar");
  await expect(confirmar).toBeDisabled();
  await page.getByTestId("priv-confirmacao").fill(`ANONIMIZAR ${c.codigo}`);
  await expect(confirmar).toBeEnabled();
  if (touch) await verificaLayout(page, { minimo: 44, navegacao: ".modal footer .btn, .modal input" });
  await confirmar.click();
  await expect(painel).toContainText("Cadastro anonimizado em");
  const depois = await api.get(`/clientes/${c.id}`);
  expect(depois.nome).toContain("[anonimizado]");
  expect(depois.documento ?? "").toBe("");
  expect(depois.ativo).toBe(false);
  await page.screenshot({ path: info.outputPath("privacidade-anonimizado.png"), fullPage: true });
});
