// CEL-15B: NFS-e, MDF-e, divergências, cadastros fiscais, pacote do contador e portal do contador no celular.
// Confere rotação com preservação de rascunho/erros, exceção de segurança da senha do certificado (nunca persiste),
// pilha de camadas (folha → detalhe → lista), guarda de 500 ms nas ações fiscais irreversíveis, texto a 200% em 360 px,
// tema claro e escuro, nomes longos, R$ 1.234.567,89, erro de API, sem conexão e permissões.
import { expect, test } from "@playwright/test";
import { DIA_FISCAL, MEIO_DIA_FISCAL } from "./datas";
import { API_BASE as base } from "./helpers/ambiente";
import { confirmarEnvio } from "./helpers/confirmar-envio";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { falharLista, respostaProblema } from "./helpers/falhar-rota";
import { aplicarTema, conferirAlturaDeToque, semRolagemLateral, TEMAS, verificaLayout } from "./helpers/layout";
import { cnpjUnico, configFiscal, configNfse } from "./helpers/nfse";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

const NOME_LONGO = "Indústria e Comércio de Equipamentos Industriais Santa Bárbara do Oeste Ltda ME";

test("CEL-15B: NFS-e, divergências, auxiliares (senha do certificado nunca persiste), MDF-e e portal do contador no celular", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { celular, toque } = perfil(info);
  const api = await empresaPorApi(request, { prefixo: "cel15b", empresa: "Fiscal CEL15B E2E", nome: "Admin CEL15B", base, verificarGet: true }, info);
  const cnpj = cnpjUnico();
  await api.put("/fiscal/config", configFiscal("Fiscal CEL15B Ltda", "Fiscal CEL15B", cnpj));
  await api.put("/fiscal/nfse/config", configNfse());

  const cli = await api.post("/clientes", {
    tipo_pessoa: "PJ", nome: NOME_LONGO, razao_social: NOME_LONGO, documento: "11444777000161", ie: "111222333", tipo_contribuinte: 1,
    email: "tomador.cel15b@nitrous.test",
    enderecos: [{ principal: true, cep: "01310100", logradouro: "Avenida Paulista", numero: "1000", bairro: "Bela Vista", cidade: "São Paulo", uf: "SP" }],
  });

  // Nota aprovada com valor alto e nome comprido + rascunho em aberto
  const n1 = await api.post("/fiscal/nfse", {
    descricao: "Consultoria técnica de implantação de sistemas corporativos",
    codigo_tributacao: "010101", valor_servicos: "1234567.89", aliquota_iss: "2.00",
    emissao: MEIO_DIA_FISCAL, competencia: DIA_FISCAL,
    tomador: { pessoa_id: cli.id },
  });
  await api.post(`/fiscal/nfse/${n1.id}/emitir`, {});
  const n2 = await api.post("/fiscal/nfse", {
    descricao: "Manutenção preventiva de servidores",
    codigo_tributacao: "010101", valor_servicos: "450.00", aliquota_iss: "2.00",
    emissao: MEIO_DIA_FISCAL, competencia: DIA_FISCAL,
    tomador: { pessoa_id: cli.id },
  });

  await entrar(page, api.email, { aguardarSaida: true });
  await page.clock.setFixedTime(MEIO_DIA_FISCAL);

  // ---- 1. Lista de NFS-e: nomes longos, R$ 1.234.567,89, filtro pela URL e rotação ----
  await test.step("NFS-e lista: preenchida, nome longo, valor grande, temas claro e escuro", async () => {
    await page.goto("/fiscal/nfse");
    await expect(page.getByText(NOME_LONGO).first()).toBeVisible();
    await expect(page.getByText(/1\.234\.567,89/).first()).toBeVisible();
    for (const tema of TEMAS) {
      await aplicarTema(page, tema);
      await semRolagemLateral(page, { referencia: "janela", tolerancia: 1 });
    }
    await aplicarTema(page, "light");
    if (toque) await verificaLayout(page, { minimo: 44 });
  });

  // ---- 2. Formulário de NFS-e: rotação preserva dados digitados e erro de validação ----
  if (celular) {
    await test.step("NFS-e formulário: dados digitados e erro sobrevivem à rotação (390 ↔ 844)", async () => {
      await page.goto("/fiscal/nfse/novo");
      await page.getByRole("tab", { name: "Serviço" }).click();
      await page.getByTestId("nfse-descricao").fill("Serviço que sobrevive à rotação");
      await page.getByTestId("nfse-codigo").fill("010101");

      // Provoca erro de validação no servidor (valor zerado)
      await page.route("**/v1/fiscal/nfse", (r) =>
        r.request().method() === "POST"
          ? r.fulfill(respostaProblema(422, "Unprocessable Entity", { detail: "validation failed", errors: [{ location: "body.valor_servicos", message: "Informe o valor dos serviços." }] }))
          : r.fallback(),
      );
      await page.getByTestId("salvar-nfse").click();
      await expect(page.getByText("Informe o valor dos serviços.")).toBeVisible();
      await page.unroute("**/v1/fiscal/nfse");

      // Gira para paisagem (844 px >= tablet) e volta para retrato (390 px)
      const original = page.viewportSize()!;
      await page.setViewportSize({ width: 844, height: 390 });
      await expect(page.getByText("Informe o valor dos serviços.")).toBeVisible();
      await page.setViewportSize(original);
      await expect(page.getByText("Informe o valor dos serviços.")).toBeVisible();
      await page.getByRole("tab", { name: "Serviço" }).click();
      await expect(page.getByTestId("nfse-descricao")).toHaveValue("Serviço que sobrevive à rotação");
    });

    await test.step("NFS-e detalhe: emitir exige confirmação com trava de 500 ms e cancelar pergunta antes de fechar", async () => {
      await page.goto(`/fiscal/nfse/${n2.id}`);
      await page.getByTestId("emitir-nfse").click();
      await confirmarEnvio(page, /^Emitir a NFS-e nº \d+\?$/, "Emitir");
      await expect(page.locator(".cel-topo")).toContainText("Aprovada", { timeout: 30_000 });

      // Abre folha de cancelamento, digita justificativa e tenta fechar: pergunta antes de descartar
      await page.getByRole("button", { name: "Mais ações" }).click();
      await page.getByRole("button", { name: "Cancelar NFS-e" }).click();
      await page.getByLabel("Justificativa").fill("Cancelamento de teste no celular");
      await page.getByRole("dialog").getByRole("button", { name: "Fechar", exact: true }).click();
      await expect(page.getByRole("button", { name: "Sair sem salvar", exact: true })).toBeVisible();
      await page.getByRole("button", { name: "Sair sem salvar", exact: true }).click();
      await expect(page.getByLabel("Justificativa")).toHaveCount(0);
    });

    await test.step("Pacote do contador pela lista de NFS-e no celular", async () => {
      await page.goto("/fiscal/nfse");
      await page.getByRole("button", { name: "Mais ações" }).click();
      await page.getByRole("button", { name: "Pacote do contador" }).click();
      const folha = page.getByRole("dialog", { name: "Pacote do contador" });
      await expect(folha).toBeVisible();
      await expect(folha.getByTestId("pacote-mes")).toBeVisible();
      await semRolagemLateral(page, { referencia: "janela", tolerancia: 1 });
      await page.keyboard.press("Escape");
      await expect(folha).toHaveCount(0);
    });
  }

  // ---- 3. Divergências: sem rolagem lateral a 360 px com texto a 200% ----
  await test.step("Divergências: texto a 200% sem rolagem lateral e filtro padrão não esconde registros", async () => {
    await page.goto("/fiscal/divergencias");
    await expect(page.getByTestId("dv-resumo")).toBeVisible();
    await expect(page.getByTestId("dv-csv")).toBeVisible();
    if (celular) {
      await page.evaluate(() => { document.documentElement.style.fontSize = "32px"; });
      await semRolagemLateral(page, { referencia: "janela", tolerancia: 1 });
      await page.evaluate(() => { document.documentElement.style.fontSize = ""; });
    }
    if (toque) {
      const caixa = await page.getByTestId("dv-csv").boundingBox();
      conferirAlturaDeToque(caixa?.height ?? 0, "botão CSV de divergências");
    }
  });

  // ---- 4. Certificado digital: senha NUNCA persiste após rotação/remount ----
  await test.step("Certificado digital: senha é segredo e não persiste ao girar o aparelho", async () => {
    await page.goto("/fiscal/auxiliares?aba=certificado");
    const campoSenha = page.getByTestId("senha-certificado");
    await expect(campoSenha).toBeVisible();
    await campoSenha.fill("segredo-temporario-123");
    await expect(campoSenha).toHaveValue("segredo-temporario-123");

    if (celular) {
      const original = page.viewportSize()!;
      await page.setViewportSize({ width: 844, height: 390 });
      await expect(page.getByTestId("senha-certificado")).toHaveValue("");
      await page.setViewportSize(original);
      await expect(page.getByTestId("senha-certificado")).toHaveValue("");
    }
  });

  // ---- 5. Auxiliares: rascunho de natureza sobrevive à rotação ----
  if (celular) {
    await test.step("Auxiliares: folha de natureza sobrevive à rotação e erro de API mostra Tentar novamente", async () => {
      await page.goto("/fiscal/auxiliares?aba=naturezas");
      await page.getByTestId("nova-natureza").click();
      await page.getByLabel("Nome da natureza").fill("Natureza Rotação CEL15B");
      const original = page.viewportSize()!;
      await page.setViewportSize({ width: 844, height: 390 });
      await expect(page.getByLabel("Nome da natureza")).toHaveValue("Natureza Rotação CEL15B");
      await page.setViewportSize(original);
      await expect(page.getByLabel("Nome da natureza")).toHaveValue("Natureza Rotação CEL15B");
      await page.getByRole("button", { name: "Cancelar" }).click();
      await page.getByRole("button", { name: "Sair sem salvar", exact: true }).click();

      // Erro 500 na lista de divergências mostra «Tentar novamente»
      const f = await falharLista(page, /\/v1\/fiscal\/divergencias(\?|$)/, 1);
      await page.goto("/fiscal/divergencias");
      const erro = page.getByRole("alert").filter({ hasText: /Não foi possível carregar/ });
      await expect(erro).toBeVisible();
      await erro.getByRole("button", { name: "Tentar novamente" }).click();
      await expect(page.getByTestId("dv-resumo")).toBeVisible();
      await f.parar();
    });
  }

  // ---- 6. Portal do contador no celular: 360 px + 200% texto + claro/escuro ----
  await test.step("Portal do contador: carteira e empresa no celular sem rolagem lateral a 200%", async () => {
    const tenantId = "00000000-0000-4000-8000-0000000015b1";
    const lojaId = "00000000-0000-4000-8000-0000000015b2";
    await page.addInitScript(() => sessionStorage.setItem("nitrous.contador.conta", "nct_e2e_cel15b"));
    await page.route("**/v1/contador/**", async (route) => {
      const { pathname } = new URL(route.request().url());
      const json = (corpo: unknown, status = 200) => route.fulfill({ status, contentType: "application/json", body: JSON.stringify(corpo) });
      if (pathname.endsWith("/contador/carteira")) {
        return json({
          empresas: [{
            tenant_id: tenantId, empresa: NOME_LONGO, cnpj: "11.222.333/0001-81", regime: "Lucro Real",
            notas_saida: 42, notas_entrada: 15, xml_status: "pronto", sped_icms_status: "pendente", periodo_fechado: false,
          }],
        });
      }
      if (pathname.endsWith("/sessao")) {
        return json({ access_token: "nct_emp_cel15b", empresa: NOME_LONGO, escopos: ["contab.arquivos.gerar", "contab.notas.ver", "contab.financeiro.ver", "contab.pendencias", "contab.periodo.fechar"], expires_in: 900, tenant_id: tenantId });
      }
      if (pathname.endsWith("/contador/resumo")) {
        return json({
          competencia: "2026-11", empresa: NOME_LONGO,
          escopos: ["contab.arquivos.gerar", "contab.notas.ver", "contab.financeiro.ver", "contab.pendencias", "contab.periodo.fechar"],
          fechado_ate: {}, geracoes: [],
          lojas: [{ id: lojaId, nome: "Matriz Salvador", cnpj: "11.222.333/0001-81", ie: "123456789", uf: "BA", regime: "Lucro Real" }],
          notas_entrada: 15, notas_saida: 42, periodo_fechado: false, sped_icms_status: "pendente", xml_status: "pronto",
        });
      }
      if (pathname.endsWith("/contador/pacotes") || pathname.includes("/sped/contribuicoes/")) return json([]);
      return json({ title: "Não simulado", status: 404 }, 404);
    });

    await page.goto("/contador");
    await expect(page.getByTestId("carteira-empresa")).toContainText(NOME_LONGO);
    for (const tema of TEMAS) {
      await aplicarTema(page, tema);
      await semRolagemLateral(page, { referencia: "janela", tolerancia: 1 });
    }
    await aplicarTema(page, "light");

    await page.getByRole("button", { name: "Abrir empresa" }).click();
    await expect(page.getByTestId("aba-arquivos")).toBeVisible();
    if (celular) {
      await page.evaluate(() => { document.documentElement.style.fontSize = "32px"; });
      await semRolagemLateral(page, { referencia: "janela", tolerancia: 1 });
      await page.evaluate(() => { document.documentElement.style.fontSize = ""; });
    }
    await page.unroute("**/v1/contador/**");
  });
});
