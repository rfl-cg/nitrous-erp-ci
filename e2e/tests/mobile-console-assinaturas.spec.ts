// CD-32, CD-10 e SAAS-08 no console do dono. Os números e as faturas vêm por interceptação (valores conhecidos); o último teste usa a
// pilha real (cobrança ligada com o Asaas falso). O banco é comum aos perfis: nenhum teste grava cobrança.
import { expect, type Page, test } from "@playwright/test";
import { capturar } from "./helpers/capturas";
import { conferirLayout, criarDono, entrarNoConsole, irPara } from "./helpers/console";
import { TEMPO } from "./helpers/tempos";

const EMPRESA = "0190f000-0000-7000-8000-000000000001";
const FATURA = "0190f000-0000-7000-8000-0000000000f1";
const regua = { aviso_antes_dias: 3, aviso_depois_dias: 5, restringir_dias: 15 };
const estadoDe = (modo: string, mais = {}) => ({ estado: { modo, variaveis_faltam: [], simulada: modo === "sandbox", eventos_com_erro: 0, divergencias: 0, ...mais }, regua });

const serie = ["08", "09", "10", "11", "12", "01", "02", "03"].map((m, i) => ({ mes: `${i < 5 ? 2026 : 2027}-${m}`, existentes: String(300 * (i + 1)), novos: String(i % 2 ? 150 : 300) }));
const receita = {
  mes: "2027-03", tem_dados: true, recorrente: "12480.00", recorrente_mes_anterior: "11900.00", pagantes: 48, valor_medio: "260.00",
  recebido_mes: "9870.00", mensalidades_pagas: 38, mensalidades: 48, em_atraso: "1194.00", empresas_em_atraso: 3, cancelamentos: 1, cancelamento_pct: 2.1,
  serie, previsao: ["2027-04", "2027-05", "2027-06"].map((mes) => ({ mes, valor: "12181.00" })),
};
const linha = (n: number, mais = {}) => ({
  empresa_id: n === 1 ? EMPRESA : EMPRESA.slice(0, -1) + n, empresa: "Comercial Exemplo de Materiais de Construção e Acabamentos Ltda", plano: "pro", plano_nome: "Pro",
  ciclo: "mensal", assinatura: "ativa", somente_consulta: false, cancela_no_fim: false, divergencia: false, fatura_id: FATURA, estado: "aberta", valor: "299.00",
  vencimento: "2027-03-20", forma: "", ...mais,
});
const linhas = [
  linha(1, { estado: "vencida", dias_atraso: 22, somente_consulta: true, vencimento: "2027-02-21", divergencia: true }),
  linha(2, { empresa: "Loja Anual", ciclo: "anual", estado: "paga", forma: "PIX", valor: "2990.00" }),
  linha(3, { empresa: "Loja Nova", assinatura: "aguardando", estado: "a_enviar" }),
];
const fatura = (id: string, estado: string, mais = {}) => ({
  id, tipo: "mensalidade", competencia: "2027-03-01", descricao: "Mensalidade do plano Pro", valor: "299.00", desconto: "0.00", vencimento: "2027-03-20",
  estado, estornado: "0.00", link: "https://sandbox.asaas.com/i/exemplo", ...mais,
});
const detalhe = {
  linha: linhas[0], valor: "299.00", valor_proximo: "269.10", adicionais: [], proximo_vencimento: "2027-04-20", pago_ate: "2027-02-28",
  desconto_percentual: "10", isenta: false, faturas: [fatura(FATURA, "vencida", { vencimento: "2027-02-21" }), fatura(FATURA.slice(0, -1) + "2", "paga", { nota_situacao: "pendente" })],
};

async function simular(page: Page, dados: { estado: unknown; receita: unknown; linhas: unknown[] }) {
  await page.route("**/v1/plataforma/cobranca/estado", (r) => r.fulfill({ json: dados.estado }));
  await page.route("**/v1/plataforma/receita", (r) => r.fulfill({ json: dados.receita }));
  await page.route(/\/v1\/plataforma\/assinaturas(\?.*)?$/, (r) => r.fulfill({ json: { items: dados.linhas, total: dados.linhas.length, page: 1, per_page: 25 } }));
  await page.route(`**/v1/plataforma/assinaturas/${EMPRESA}`, (r) => r.fulfill({ json: detalhe }));
}

test("assinaturas: números, lista, ficha e ação de dinheiro com motivo e código", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { email, segredo } = await criarDono(page, request, info);
  await simular(page, { estado: estadoDe("sandbox", { divergencias: 1 }), receita, linhas });
  await entrarNoConsole(page, email, segredo);
  await irPara(page, /Assinaturas e pagamentos/);
  await expect(page.getByRole("heading", { level: 1, name: "Assinaturas e pagamentos" })).toBeVisible();
  await expect(page.getByTestId("estado-cobranca")).toContainText("Ambiente de testes");
  await expect(page.getByText("R$ 12.480,00").first()).toBeVisible();
  await expect(page.getByText("38 de 48 mensalidades pagas")).toBeVisible();
  await expect(page.getByText("Em atraso há 22 dias")).toBeVisible();
  await expect(page.getByRole("heading", { name: "Previsão de receita (estimativa)" })).toBeVisible();
  await conferirLayout(page, info, "assinaturas");
  await capturar(page, info, "console", "assinaturas", true);

  await page.getByRole("button", { name: /^Abrir assinatura: Comercial Exemplo/ }).click();
  const ficha = page.getByRole("dialog", { name: /^Comercial Exemplo/ });
  await expect(ficha.getByText("R$ 269,10")).toBeVisible();
  await expect(ficha.getByRole("button", { name: /^Estornar pagamento:/ })).toBeVisible();
  await capturar(page, info, "console", "assinatura-ficha");

  let enviado: Record<string, unknown> | undefined;
  await page.route(`**/v1/plataforma/assinaturas/${EMPRESA}/desconto`, async (r) => {
    enviado = r.request().postDataJSON();
    await r.fulfill({ json: detalhe });
  });
  await ficha.getByRole("button", { name: "Aplicar desconto" }).click();
  const desconto = page.getByRole("dialog", { name: "Desconto na mensalidade" });
  await desconto.getByLabel("Desconto (%)").fill("12,5");
  await desconto.getByRole("button", { name: "Salvar desconto" }).click();
  await expect(desconto.getByLabel("Motivo")).toHaveAttribute("aria-invalid", "true");
  expect(enviado, "sem motivo nada é enviado").toBeUndefined();
  await desconto.getByLabel("Motivo").fill("desconto combinado no teste");
  await desconto.getByLabel("Código do aplicativo autenticador").fill("123456");
  await capturar(page, info, "console", "assinatura-desconto");
  await desconto.getByRole("button", { name: "Salvar desconto" }).click();
  await expect(page.getByText("Desconto atualizado.")).toBeVisible();
  expect(enviado).toMatchObject({ percentual: "12.5", motivo: "desconto combinado no teste", codigo_autenticador: "123456" });
});

test("assinaturas: cobrança desativada e sem dados não mostram números nem ações de dinheiro", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { email, segredo } = await criarDono(page, request, info);
  const vazia = { mes: "2027-03", tem_dados: false, pagantes: 0, mensalidades_pagas: 0, mensalidades: 0, empresas_em_atraso: 0, cancelamentos: 0, serie: [], previsao: [] };
  await simular(page, { estado: estadoDe("desligada", { variaveis_faltam: ["NITROUS_COBRANCA"] }), receita: vazia, linhas: [] });
  await entrarNoConsole(page, email, segredo);
  await irPara(page, /Assinaturas e pagamentos/);
  await expect(page.getByTestId("estado-cobranca")).toContainText("Cobrança desativada");
  await expect(page.getByText("Nenhuma assinatura criada")).toBeVisible();
  await expect(page.getByText("Nenhuma mensalidade encontrada")).toBeVisible();
  await expect(page.getByRole("button", { name: "Nova cobrança" })).toHaveCount(0);
  await expect(page.getByText("R$")).toHaveCount(0);
  await conferirLayout(page, info, "assinaturas-desligada");
  await capturar(page, info, "console", "assinaturas-desligada", true);
});

test("assinaturas: pilha real, simulação de preço, negócio no mês, funil e resultado dos cupons", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { email, segredo } = await criarDono(page, request, info);
  await entrarNoConsole(page, email, segredo);
  await expect(page.getByRole("heading", { name: "Negócio no mês" })).toBeVisible();

  await irPara(page, /Assinaturas e pagamentos/);
  await expect(page.getByTestId("estado-cobranca")).toContainText("Ambiente de testes");
  await expect(page.getByRole("heading", { name: "Régua de cobrança" })).toBeVisible();
  await expect(page.getByRole("alert")).toHaveCount(0);

  await irPara(page, /^Planos$/);
  await page.getByRole("button", { name: "Simular alteração de preço" }).click();
  const simulacao = page.getByRole("dialog", { name: "Simular alteração de preço" });
  await simulacao.getByLabel("Plano", { exact: true }).selectOption({ label: "Essencial" });
  await simulacao.getByLabel("Preço mensal novo (R$)").fill("120");
  await simulacao.getByRole("button", { name: "Simular", exact: true }).click();
  await expect(simulacao.getByText("Assinaturas ativas do plano")).toBeVisible();
  await capturar(page, info, "console", "plano-simulacao");
  await simulacao.getByRole("button", { name: "Cancelar" }).click();
  await simulacao.getByRole("alertdialog").getByRole("button", { name: "Descartar", exact: true }).click();

  await irPara(page, /^Funil de cadastro$/);
  await expect(page.getByRole("heading", { name: /^Do plano ao pagamento/ })).toBeVisible();
  await conferirLayout(page, info, "funil-cobranca");
  await capturar(page, info, "console", "funil", true);

  await page.route("**/v1/plataforma/cupons/resultado", (r) => r.fulfill({
    json: {
      desconto_mes: "184.00", beneficios_encerrados: 9, contratou_depois: 7,
      por_cupom: [{ nome: "PARCEIRO10", empresas: 6, receita: "1794.00" }], por_parceiro: [{ nome: "Contador Exemplo", empresas: 6, receita: "1794.00" }],
    },
  }));
  await irPara(page, /^Cupons$/);
  await expect(page.getByText("7 de 9")).toBeVisible();
  await expect(page.getByText("Contador Exemplo")).toBeVisible();
  await conferirLayout(page, info, "cupons-resultado");
  await capturar(page, info, "console", "cupons-resultado", true);
});
