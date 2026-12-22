import { useRef, useState } from "react";
import { digits, limparCNPJ } from "./format";
import { api } from "./session";
import { mensagemErroCNPJ, mesclarConsultaCNPJ, normalizarReceita, type ConsultaCNPJ, type DadosEmpresa, type EmpresaReceita, type OpcoesNormalizar } from "./consulta-cnpj-mapa";
import { consultarCEP } from "./consulta-cep";
import { criarSequenciaCEP, mesclarConsultaCEP, msgFalhaCEP } from "./consulta-cep-mapa";

export * from "./consulta-cnpj-mapa";

/**
 * Consulta de CNPJ (Receita): o único lugar do web que chama `/consultas/cnpj` e normaliza a resposta (TD-02). A de CEP fica em `consulta-cep.ts` (TD-02b).
 * Primeiro acesso (E-04), «Configurar o Nitrous» (ONB-01), dados da empresa, cadastro de pessoa e dados fiscais da loja
 * usam `consultarReceita` ou o hook abaixo e só escolhem quais campos preencher. O mapeamento puro fica em `consulta-cnpj-mapa.ts`.
 */

/** Chama a consulta com o CNPJ (só os caracteres válidos) e devolve a resposta crua. Lança `ApiError` se falhar. */
async function buscarEmpresaReceita(cnpj: string): Promise<EmpresaReceita> {
  return api.call(api.client.GET("/consultas/cnpj/{cnpj}", { params: { path: { cnpj: limparCNPJ(cnpj) } } }));
}

/** Como `buscarEmpresaReceita`, mas devolve a resposta normalizada. Lança `ApiError` se falhar. */
export async function consultarReceita(cnpj: string, o?: OpcoesNormalizar): Promise<ConsultaCNPJ> {
  return normalizarReceita(await buscarEmpresaReceita(cnpj), o);
}

export type ResultadoCNPJ = { dados?: DadosEmpresa; empresa?: EmpresaReceita; erro?: string; aviso?: string };

export function useConsultaCNPJ() {
  const [buscando, setBuscando] = useState(false);
  const cepSeq = useRef(criarSequenciaCEP());
  /** Busca o CNPJ de `d.cnpj` e devolve os dados mesclados. Falha da consulta vira `aviso` (a pessoa preenche à mão). */
  const consultar = async (d: DadosEmpresa): Promise<ResultadoCNPJ> => {
    const num = limparCNPJ(d.cnpj);
    if (num.length !== 14) return { erro: "Digite os 14 caracteres do CNPJ." };
    setBuscando(true);
    try {
      const r = await buscarEmpresaReceita(num);
      const aviso = normalizarReceita(r).alerta ? `CNPJ com situação ${r.situacao}. Confira antes de seguir.` : undefined;
      return { dados: mesclarConsultaCNPJ(d, r), empresa: r, aviso };
    } catch (e) {
      return { aviso: mensagemErroCNPJ(e) };
    } finally {
      setBuscando(false);
    }
  };
  /** Busca o CEP de `d.cep` e devolve os dados mesclados. Resposta de uma consulta que outra mais nova superou volta vazia (`{}`): quem chama não preenche nada (TD-04). */
  const buscarCEP = async (d: DadosEmpresa): Promise<ResultadoCNPJ> => {
    const cep = digits(d.cep);
    if (cep.length !== 8) return { erro: "Digite os 8 números do CEP." };
    const minha = cepSeq.current.abrir("");
    setBuscando(true);
    try {
      const r = await consultarCEP(cep);
      return cepSeq.current.atual("", minha) ? { dados: mesclarConsultaCEP(d, r) } : {};
    } catch (e) {
      return cepSeq.current.atual("", minha) ? { erro: msgFalhaCEP(e) } : {};
    } finally {
      setBuscando(false);
    }
  };
  return { buscando, consultar, consultarCEP: buscarCEP };
}

/** Grava `campos` por cima dos dados atuais da loja (os dados fiscais que «Dados fiscais da loja» também usa) e devolve o que ficou. */
export async function gravarDadosLoja(loja: string, campos: Partial<DadosEmpresa>): Promise<DadosEmpresa> {
  const atual = await api.call(api.client.GET("/lojas/{id}/empresa", { params: { path: { id: loja } } }));
  return api.call(api.client.PUT("/lojas/{id}/empresa", { params: { path: { id: loja } }, body: { ...atual, ...campos } }));
}
