import type { Schemas } from "@nitrous/api-client";

// Corpo de edição de uma forma de pagamento e de uma conta bancária já gravadas (o PUT pede o registro inteiro). Usado pelas
// Opções auxiliares do Financeiro e pelo «Configurar o Nitrous» (ONB-02): quem muda um campo manda o resto como está.

export const formaParaEdicao = (f: Schemas["FinFormaPagamento"]): Schemas["FinFormaPagamentoInput"] & { id: string } => ({
  id: f.id,
  versao: f.atualizado_em,
  nome: f.nome,
  tipo: f.tipo,
  ativo: f.ativo,
  conta_bancaria_id: f.conta_bancaria_id ?? undefined,
  disponivel_em: f.disponivel_em,
  confirmacao_automatica: f.confirmacao_automatica,
  max_parcelas: f.max_parcelas,
  intervalo_dias: f.intervalo_dias,
  prazo_primeira_dias: f.prazo_primeira_dias,
  taxa_banco: f.taxa_banco,
  taxa_operadora: f.taxa_operadora,
  juros_multa_pct: f.juros_multa_pct,
  juros_mora_pct: f.juros_mora_pct,
  emite_boleto: f.emite_boleto,
});

export const contaParaEdicao = (c: Schemas["ContaBancaria"]) => ({
  id: c.id, versao: c.atualizado_em, nome: c.nome, banco: c.banco, agencia: c.agencia, conta: c.conta,
  modalidade: c.modalidade, codigo_contabil: c.codigo_contabil, integracao: c.integracao,
  pix_tipo: c.pix_tipo || undefined, pix_chave: c.pix_chave, regra_cpf_cnpj: c.regra_cpf_cnpj,
  regra_exata: c.regra_exata, regra_aproximada: c.regra_aproximada, regra_descricao: c.regra_descricao,
  saldo_inicial: c.saldo_inicial, ativo: c.ativo, loja_ids: c.loja_ids,
});

/** Padrões de uma conta bancária nova. Sem `loja_ids`, o servidor a deixa em todas as lojas. */
export const contaNova = (): Schemas["ContaBancariaInput"] & { saldo_inicial: string } => ({
  nome: "", modalidade: "pj", integracao: "ofx", saldo_inicial: "", regra_cpf_cnpj: true,
  regra_exata: true, regra_aproximada: true, regra_descricao: false, ativo: true,
});
