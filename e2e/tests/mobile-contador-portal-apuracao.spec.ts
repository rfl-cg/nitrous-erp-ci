import { expect, test } from "@playwright/test";
import { semRolagemLateral } from "./helpers/layout";

// UX-35: o portal do contador mostra a apuração do SPED com o dinheiro formatado («R$ 36,00», «R$ 1.234,56»), não o texto da API
// («36.00»). A API é simulada na própria página (resposta fixa do formato real: texto com ponto), sem banco e sem convite:
// só o que a tela faz com o valor entra no teste. Roda no computador e nos perfis de toque (celular e tablet).

const TENANT = "00000000-0000-4000-8000-000000000035";
const LOJA = "00000000-0000-4000-8000-000000000036";

const geracao = (tipo: "sped_icms_ipi" | "sped_contribuicoes", resumo: Record<string, string>) => ({
  ator_nome: "Contador E2E", avisos: 0, bloqueantes: 0, bytes: 0, competencia: "2026-11", criado_em: "2026-12-01T12:00:00Z", gerado: false,
  id: `00000000-0000-4000-8000-0000000000${tipo === "sped_icms_ipi" ? "41" : "42"}`, loja_id: LOJA, nome_arquivo: "", pendencias: [], recibo: "", resumo, sha256: "",
  tipo, validado_pva: false, versao_leiaute: "",
});

const resumoEmpresa = {
  competencia: "2026-11", empresa: "Empresa Apuração E2E", escopos: ["contab.arquivos.gerar", "contab.notas.ver"], fechado_ate: {},
  geracoes: [
    geracao("sped_icms_ipi", { icms_debitos: "36.00", icms_creditos: "1234.56", icms_recolher: "0.00", saldo_credor_transportar: "1234567.80", guia: "Guia fictícia." }),
    geracao("sped_contribuicoes", { pis_contribuicao: "36.00", pis_credito: "1234.50", pis_recolher: "0.00", cofins_contribuicao: "166.00", cofins_credito: "5678.90", cofins_recolher: "0.00", guia: "Guia fictícia." }),
  ],
  lojas: [{ cnpj: "11222333000181", id: LOJA, ie: "123456789", nome: "Loja E2E", regime: "Lucro Real", uf: "SP" }],
  notas_entrada: 0, notas_saida: 0, periodo_fechado: false, sped_icms_status: "pendente", xml_status: "pendente",
};

test("portal do contador: a apuração do ICMS e do PIS/Cofins aparece em reais, com vírgula e milhar", async ({ page }) => {
  await page.addInitScript(() => sessionStorage.setItem("nitrous.contador.conta", "nct_e2e_apuracao"));
  await page.route("**/v1/contador/**", async (route) => {
    const { pathname } = new URL(route.request().url());
    const json = (corpo: unknown, status = 200) => route.fulfill({ status, contentType: "application/json", body: JSON.stringify(corpo) });
    if (pathname.endsWith("/sessao")) return json({ access_token: "nct_e2e_empresa", empresa: resumoEmpresa.empresa, escopos: resumoEmpresa.escopos, expires_in: 900, tenant_id: TENANT });
    if (pathname.endsWith("/contador/resumo")) return json(resumoEmpresa);
    if (pathname.endsWith("/contador/pacotes") || pathname.includes("/sped/contribuicoes/")) return json([]);
    return json({ title: "Não simulado", status: 404 }, 404);
  });

  await page.goto(`/contador/empresa/${TENANT}?mes=2026-11`);
  await page.getByTestId("aba-sped").click();

  const icms = page.getByTestId("sped-resultado");
  await expect(icms).toContainText("ICMS: débitos R$ 36,00 · créditos R$ 1.234,56 · a recolher R$ 0,00 · saldo credor a transportar R$ 1.234.567,80");
  await expect(icms).not.toContainText("36.00");
  await expect(icms).not.toContainText("1234.56");

  const pis = page.getByTestId("contrib-resultado");
  await expect(pis).toContainText("PIS: contribuição R$ 36,00 · crédito R$ 1.234,50 · a recolher R$ 0,00");
  await expect(pis).toContainText("Cofins: contribuição R$ 166,00 · crédito R$ 5.678,90 · a recolher R$ 0,00");
  await expect(pis).not.toContainText("1234.50");
  await semRolagemLateral(page, { referencia: "janela", tolerancia: 1 });
});
