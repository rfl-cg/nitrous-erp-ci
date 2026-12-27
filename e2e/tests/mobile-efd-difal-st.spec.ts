import { expect, test } from "@playwright/test";
import { apiLogada, cadastrarEmpresa } from "./helpers/empresa";
import { semRolagemLateral } from "./helpers/layout";
import { configFiscal } from "./helpers/nfse";
import { emailUnico } from "./helpers/unico";

// SPED-55: a apuração do DIFAL e da ST na EFD nasce desligada e só o administrador liga, em Fiscal › Configurações. No portal do
// contador, só a loja com a chave ligada mostra as guias por UF, que vão no pedido do SPED. A primeira parte usa a API de verdade;
// a do portal é simulada na própria página (o arquivo E200/E300 é coberto pelos testes Go). Roda no computador e nos perfis de toque.

const CHAVE = "Apurar DIFAL e ST na EFD";
const TENANT = "00000000-0000-4000-8000-000000000055";
const LOJA = "00000000-0000-4000-8000-000000000056";

test("fiscal: o administrador liga a apuração do DIFAL e da ST na EFD, que nasce desligada", async ({ page }, info) => {
  const email = emailUnico("efd.difal", info);
  await cadastrarEmpresa(page, "Mercado DIFAL E2E", email);
  const api = await apiLogada(page.request, email);
  await api.put("/fiscal/config", configFiscal("Mercado DIFAL Ltda", "Mercado DIFAL"));
  expect((await api.get("/fiscal/config")).efd_difal_st).toBeFalsy();

  await page.goto("/fiscal/auxiliares");
  await page.getByRole("tab", { name: "Configurações" }).click();
  const chave = page.getByRole("switch", { name: CHAVE });
  await expect(page.getByText("valide no PVA um arquivo gerado com esta chave")).toBeVisible();
  await expect(chave).toHaveAttribute("aria-checked", "false");
  await chave.click();
  await expect(chave).toHaveAttribute("aria-checked", "true");
  await semRolagemLateral(page, { referencia: "janela", tolerancia: 1 });
  await page.getByTestId("salvar-config-fiscal").click();
  await expect(page.getByText("Configurações fiscais salvas")).toBeVisible();
  expect((await api.get("/fiscal/config")).efd_difal_st).toBe(true);
});

const resumoEmpresa = (ligada: boolean) => ({
  competencia: "2026-11", empresa: "Empresa DIFAL E2E", escopos: ["contab.arquivos.gerar", "contab.notas.ver"], fechado_ate: {},
  geracoes: [{
    ator_nome: "Contador E2E", avisos: 0, bloqueantes: 1, bytes: 0, competencia: "2026-11", criado_em: "2026-12-01T12:00:00Z", gerado: false,
    id: "00000000-0000-4000-8000-000000000057", loja_id: LOJA, nome_arquivo: "", recibo: "", sha256: "", tipo: "sped_icms_ipi", validado_pva: false, versao_leiaute: "020",
    pendencias: [{ codigo: "e316_difal", gravidade: "bloqueante", texto: "Informe a guia do DIFAL de RJ." }],
    resumo: {
      icms_debitos: "0.00", icms_creditos: "0.00", icms_recolher: "0.00", saldo_credor_transportar: "0.00", guia: "",
      difal_st: [{ uf: "RJ", st_recolher: "0.00", st_saldo: "0.00", difal_recolher: "1234.56", difal_saldo: "0.00", fcp_recolher: "20.00", fcp_saldo: "0.00" }],
    },
  }],
  lojas: [{ cnpj: "11222333000181", id: LOJA, ie: "123456789", nome: "Loja E2E", regime: "Lucro Real", uf: "SP", efd_difal_st: ligada }],
  notas_entrada: 0, notas_saida: 0, periodo_fechado: false, sped_icms_status: "pendente", xml_status: "pendente",
});

for (const ligada of [true, false]) {
  test(`portal do contador: loja com a apuração ${ligada ? "ligada pede as guias por UF" : "desligada fica como antes"}`, async ({ page }) => {
    const pedidos: Record<string, unknown>[] = [];
    await page.addInitScript(() => sessionStorage.setItem("nitrous.contador.conta", "nct_e2e_difal"));
    await page.route("**/v1/contador/**", async (route) => {
      const { pathname } = new URL(route.request().url());
      const resumo = resumoEmpresa(ligada);
      const json = (corpo: unknown, status = 200) => route.fulfill({ status, contentType: "application/json", body: JSON.stringify(corpo) });
      if (pathname.endsWith("/sessao")) return json({ access_token: "nct_e2e_empresa", empresa: resumo.empresa, escopos: resumo.escopos, expires_in: 900, tenant_id: TENANT });
      if (pathname.endsWith("/contador/resumo")) return json(resumo);
      if (pathname.endsWith("/contador/pacotes") || pathname.includes("/sped/contribuicoes/")) return json([]);
      if (pathname.endsWith("/sped/checar")) {
        pedidos.push(route.request().postDataJSON() as Record<string, unknown>);
        return json(resumo.geracoes[0]);
      }
      return json({ title: "Não simulado", status: 404 }, 404);
    });

    await page.goto(`/contador/empresa/${TENANT}?mes=2026-11`);
    await page.getByTestId("aba-sped").click();
    await expect(page.getByTestId("sped-checar")).toBeVisible();

    if (ligada) {
      const rj = page.getByTestId("apuracao-RJ");
      await expect(rj).toContainText("DIFAL R$ 1.234,56 · FCP R$ 20,00");
      await rj.getByLabel("COD_REC do DIFAL (RJ)").fill("100102");
      await rj.getByLabel("Vencimento do DIFAL (RJ)").fill("2026-12-09");
      await rj.getByText("Inscrição de substituto e saldos anteriores").click();
      await rj.getByLabel("A inscrição de substituto em RJ acabou").check();
      await expect(rj.getByLabel("Inscrição estadual de substituto (RJ)")).toBeDisabled();
      await page.getByLabel("Outra UF").selectOption("MG");
      await page.getByRole("button", { name: "Adicionar UF" }).click();
      await expect(page.getByTestId("apuracao-MG")).toBeVisible();
      await page.getByText("Ajustes da apuração (E220 e E311)").click();
      await page.getByRole("button", { name: "Adicionar ajuste" }).click();
      await page.getByLabel("Descrição").fill("Dedução de teste");
      // ajuste com algo digitado e sem código não some calado: a tela pede o código e nada é enviado
      await page.getByTestId("sped-checar").click();
      await expect(page.getByRole("alert")).toContainText("Informe o código do ajuste 1 ou remova-o.");
      expect(pedidos).toHaveLength(0);
      await page.getByLabel("Código do ajuste").fill("rj249999");
      await page.getByLabel("Valor (R$)").fill("10,00");
    } else {
      await expect(page.getByTestId("apuracao-uf")).toHaveCount(0);
    }
    await semRolagemLateral(page, { referencia: "janela", tolerancia: 1 });

    await page.getByTestId("sped-checar").click();
    await expect.poll(() => pedidos.length).toBe(1);
    if (ligada) {
      expect(pedidos[0].ufs).toEqual([{ uf: "RJ", difal_cod_receita: "100102", difal_vencimento: "2026-12-09", remover_ie_st: true, ie_st: "" }]);
      expect(pedidos[0].ajustes).toEqual([expect.objectContaining({ codigo: "RJ249999", descricao: "Dedução de teste" })]);
    } else {
      expect(pedidos[0]).not.toHaveProperty("ufs");
      expect(pedidos[0]).not.toHaveProperty("ajustes");
    }
  });
}
