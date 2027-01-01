// CEL-15B: o que não pode se perder nem sair pela metade nas telas fiscais. Configurações fiscais (versão lida e último número das
// séries sobrevivem à troca de aba e à rotação; gravação de outra pessoa é recusada), certificado selecionado visível, envio em
// andamento que não deixa a folha fechar e exclusão de atividade desistida que mantém o que foi digitado.
import { expect, test } from "@playwright/test";
import { DIA_FISCAL, MEIO_DIA_FISCAL } from "./datas";
import { API_BASE as base } from "./helpers/ambiente";
import { confirmarEnvio } from "./helpers/confirmar-envio";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { cnpjUnico, configFiscal, configNfse } from "./helpers/nfse";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

test("CEL-15B: configurações fiscais com versão e último número, envio travado e exclusão desistida", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { celular } = perfil(info);
  const api = await empresaPorApi(request, { prefixo: "cel15bcfg", empresa: "Fiscal Envio CEL15B E2E", nome: "Admin Envio", base, verificarGet: true }, info);
  const modelo = configFiscal("Fiscal Envio Ltda", "Fiscal Envio", cnpjUnico());
  const config = { ...modelo, nfe: { ...modelo.nfe, ultimo: 41 } };
  await api.put("/fiscal/config", config);
  await api.put("/fiscal/nfse/config", configNfse());
  await api.post("/fiscal/nfse/atividades", { nome: "Instalação CEL15B", codigo_tributacao: "010101", codigo_municipal: "", nbs: "", cnae: "", descricao: "Cabeamento", aliquota_iss: "5.00", ativa: true });
  const cli = await api.post("/clientes", {
    tipo_pessoa: "PJ", nome: "Mercado Serra", razao_social: "Comercial Serra Ltda", documento: "11444777000161", ie: "111222333", tipo_contribuinte: 1,
    enderecos: [{ principal: true, cep: "01310100", logradouro: "Avenida Paulista", numero: "1000", bairro: "Bela Vista", cidade: "São Paulo", uf: "SP" }],
  });
  const nota = await api.post("/fiscal/nfse", {
    descricao: "Suporte técnico mensal", codigo_tributacao: "010101", valor_servicos: "300.00", aliquota_iss: "2.00",
    emissao: MEIO_DIA_FISCAL, competencia: DIA_FISCAL, tomador: { pessoa_id: cli.id },
  });
  await api.post(`/fiscal/nfse/${nota.id}/emitir`, {});

  await entrar(page, api.email, { aguardarSaida: true });
  await page.clock.setFixedTime(MEIO_DIA_FISCAL);

  const fantasia = () => page.getByLabel("Nome fantasia");
  const trocarDeAbaEVoltar = async () => {
    await page.getByRole("tab", { name: "Certificado digital" }).click();
    await expect(page.getByTestId("arquivo-certificado")).toBeVisible();
    await page.getByRole("tab", { name: "Configurações" }).click();
  };
  const salvarEConferir = async () => {
    // o corpo se lê na rota: o cliente da API clona o pedido e o evento «request» chega sem ele
    const gravado: { corpo?: { versao?: string; nfe: { ultimo: number }; nfe_ultimo_original?: number } } = {};
    await page.route("**/v1/fiscal/config**", async (route) => {
      if (route.request().method() === "PUT") gravado.corpo = route.request().postDataJSON();
      await route.fallback();
    });
    await page.getByTestId("salvar-config-fiscal").click();
    await expect.poll(() => gravado.corpo, { message: "a gravação das configurações fiscais não saiu" }).toBeTruthy();
    await page.unroute("**/v1/fiscal/config**");
    const corpo = gravado.corpo!;
    expect(corpo.versao, "sem a versão lida a gravação de outra pessoa não é percebida").toBeTruthy();
    expect(corpo.nfe.ultimo, "o último número enviado é o que a pessoa viu").toBe(41);
    expect(corpo.nfe_ultimo_original).toBe(41);
    await expect(page.getByText("Configurações fiscais salvas").last()).toBeVisible();
  };

  await test.step("Configurações fiscais: trocar de aba e salvar leva a versão e o último número", async () => {
    await page.goto("/fiscal/auxiliares?aba=configuracoes");
    await fantasia().fill("Fiscal Aba");
    await trocarDeAbaEVoltar();
    await expect(fantasia()).toHaveValue("Fiscal Aba");
    await salvarEConferir();
  });

  if (celular) {
    await test.step("Configurações fiscais: girar o aparelho e salvar leva a versão e o último número", async () => {
      await fantasia().fill("Fiscal Girado");
      const original = page.viewportSize()!;
      await page.setViewportSize({ width: 844, height: 390 });
      await expect(fantasia()).toHaveValue("Fiscal Girado");
      await salvarEConferir();
      await page.setViewportSize(original);
    });
  }

  await test.step("Configurações fiscais: gravação de outra pessoa é recusada depois da troca de aba", async () => {
    await fantasia().fill("Fiscal Conflito");
    await page.getByRole("tab", { name: "Certificado digital" }).click();
    const atual = await api.get("/fiscal/config");
    await api.put("/fiscal/config", { ...config, fantasia: "Gravada por outra pessoa", versao: atual.atualizado_em });
    await page.getByRole("tab", { name: "Configurações" }).click();
    await expect(fantasia()).toHaveValue("Fiscal Conflito");
    await page.getByTestId("salvar-config-fiscal").click();
    await expect(page.getByRole("button", { name: "Recarregar" })).toBeVisible();
    expect((await api.get("/fiscal/config")).fantasia).toBe("Gravada por outra pessoa");
  });

  await test.step("Certificado: o arquivo selecionado aparece pelo nome e pode ser removido", async () => {
    await page.goto("/fiscal/auxiliares?aba=certificado");
    await page.getByTestId("arquivo-certificado").setInputFiles({ name: "certificado-teste.pfx", mimeType: "application/x-pkcs12", buffer: Buffer.from("teste") });
    await expect(page.getByTestId("certificado-escolhido")).toContainText("certificado-teste.pfx");
    if (celular) {
      const original = page.viewportSize()!;
      await page.setViewportSize({ width: 844, height: 390 });
      await expect(page.getByTestId("certificado-escolhido")).toContainText("certificado-teste.pfx");
      await page.getByRole("button", { name: "Remover arquivo" }).click();
      await expect(page.getByTestId("certificado-escolhido")).toHaveCount(0);
      await page.setViewportSize(original);
    } else {
      await page.getByRole("button", { name: "Remover arquivo" }).click();
      await expect(page.getByTestId("certificado-escolhido")).toHaveCount(0);
    }
  });

  if (!celular) return;

  await test.step("Atividade: desistir da exclusão mantém a folha e o que foi digitado", async () => {
    await page.goto("/fiscal/nfse/atividades");
    await page.getByTestId("linha-atividade").click();
    await page.getByTestId("atividade-nome").fill("Instalação alterada");
    await page.getByRole("button", { name: "Excluir", exact: true }).click();
    const pergunta = page.getByRole("dialog", { name: /^Excluir a atividade/ });
    await pergunta.getByRole("button", { name: "Cancelar", exact: true }).click();
    await expect(pergunta).toBeHidden();
    await expect(page.getByTestId("atividade-nome")).toHaveValue("Instalação alterada");
  });

  await test.step("NFS-e: durante o envio do cancelamento a folha não fecha", async () => {
    await page.goto(`/fiscal/nfse/${nota.id}`);
    await page.getByRole("button", { name: "Mais ações" }).click();
    await page.getByRole("button", { name: "Cancelar NFS-e" }).click();
    await page.getByLabel("Justificativa").fill("Serviço lançado por engano nesta competência");
    let liberar!: () => void;
    const resposta = new Promise<void>((r) => { liberar = r; });
    await page.route("**/v1/fiscal/nfse/*/cancelar", async (route) => {
      await resposta;
      await route.fallback();
    });
    const enviar = page.getByTestId("confirmar-cancelamento");
    await expect(enviar).not.toHaveAttribute("aria-disabled", "true");
    await enviar.click();
    const folha = page.getByRole("dialog", { name: /^Cancelar a NFS-e nº/ });
    await expect(folha.getByRole("button", { name: "Voltar", exact: true })).toBeDisabled();
    await page.keyboard.press("Escape");
    await folha.getByRole("button", { name: "Fechar", exact: true }).click();
    await expect(folha).toBeVisible();
    await expect(page.getByRole("button", { name: "Sair sem salvar", exact: true })).toHaveCount(0);
    liberar();
    await expect(folha).toHaveCount(0, { timeout: 40_000 });
    await expect(page.locator(".cel-topo")).toContainText("Cancelada");
    await page.unroute("**/v1/fiscal/nfse/*/cancelar");
  });
});
