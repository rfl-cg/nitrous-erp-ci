import type { Schemas } from "@nitrous/api-client";
import { api } from "../../lib/session";
import { lerComoDataUrl } from "../../lib/reduzir-foto";

// O que as Configurações fiscais e o «Configurar o Nitrous» (ONB-02) mandam igual ao salvar: a configuração inteira da loja
// (o PUT pede tudo) e o certificado A1. Quem muda um campo manda o resto como leu.

/** A configuração lida sem os campos que só o servidor escreve. */
export function dadosDaConfig(c: Schemas["FiscalConfig"]): Schemas["FiscalConfigInput"] {
  const { loja_id: _a, loja_nome: _b, csc_definido: _c, csc_definido_homologacao: _g, csc_definido_producao: _h, certificado: _d, pendencias: _e, avisos_perfil: _p, avisos_virada: _v, qr_versao_travada: _f, numeracao: _n, numeracoes: _m, atualizado_em: _q, ...dados } = c;
  return dados;
}

/** Último número de uma série em um ambiente (0 se nunca foi usada). */
export const ultimoDaSerie = (numeracoes: Schemas["NumeracaoSerie"][] | undefined, modelo: 55 | 65, serie: number, ambiente: number) =>
  numeracoes?.find((n) => n.modelo === modelo && n.serie === serie && n.ambiente === ambiente)?.ultimo ?? 0;

/** Corpo do PUT /fiscal/config a partir do formulário `v` e da configuração `antes`. `limparCSC` apaga o CSC do ambiente. */
export function corpoSalvarConfig({ v, antes, versao, numeracoes, csc = {}, limparCSC, travaQR }: {
  v: Schemas["FiscalConfigInput"];
  antes: Schemas["FiscalConfig"];
  versao?: string;
  numeracoes?: Schemas["NumeracaoSerie"][];
  csc?: { 1?: string; 2?: string };
  limparCSC?: 1 | 2;
  travaQR?: number;
}): Schemas["FiscalConfigInput"] {
  const n = antes.nfce;
  return {
    ...v,
    versao,
    nfe_ultimo_original: ultimoDaSerie(numeracoes, 55, v.nfe.serie, v.nfe.ambiente),
    nfce_ultimo_original: ultimoDaSerie(numeracoes, 65, v.nfce.serie, v.nfce.ambiente),
    nfce: {
      ...v.nfce,
      id_token: undefined,
      id_token_homologacao: v.nfce.id_token_homologacao !== n.id_token_homologacao ? v.nfce.id_token_homologacao : undefined,
      id_token_producao: v.nfce.id_token_producao !== n.id_token_producao ? v.nfce.id_token_producao : undefined,
      qr_versao_homologacao: !travaQR && v.nfce.qr_versao_homologacao !== n.qr_versao_homologacao ? v.nfce.qr_versao_homologacao : undefined,
      qr_versao_producao: !travaQR && v.nfce.qr_versao_producao !== n.qr_versao_producao ? v.nfce.qr_versao_producao : undefined,
    },
    csc_homologacao: limparCSC === 2 ? undefined : csc[2] || undefined,
    csc_producao: limparCSC === 1 ? undefined : csc[1] || undefined,
    limpar_csc_homologacao: limparCSC === 2 || undefined,
    limpar_csc_producao: limparCSC === 1 || undefined,
    atividade_sn: v.atividade_sn || undefined,
  };
}

/** Envia o certificado A1 (.pfx/.p12) da loja. O arquivo e a senha nunca voltam. */
export async function enviarCertificadoA1(loja: string, arquivo: File, senha: string, versao: string | undefined) {
  let base64: string;
  try {
    base64 = (await lerComoDataUrl(arquivo)).split(",")[1] ?? "";
  } catch {
    throw new Error("Não foi possível ler o arquivo.");
  }
  return api.call(api.client.PUT("/fiscal/certificado", { params: { query: { loja_id: loja } }, body: { arquivo: base64, senha, versao } }));
}
