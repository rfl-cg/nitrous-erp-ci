import type { Schemas } from "@nitrous/api-client";
import type { DadosEmpresa } from "./consulta-cnpj-mapa";
import { ehNaoEncontrado, msgErroSimples } from "./erro.ts";

/**
 * Parte pura da consulta de CEP (TD-02b): normaliza a resposta da API e mescla nos dados da empresa. Fica separada de
 * `consulta-cep.ts` (que chama a API) para o teste unitário rodar no Node sem a sessão. Todas as telas que buscam CEP
 * (dados da empresa, primeiro acesso, «Configurar o Nitrous», cadastro de pessoa, funcionário) usam daqui e só escolhem
 * quais campos preencher.
 */

/** Endereço do CEP já normalizado: textos nunca nulos (`codigo_ibge` vazio quando a API não acha a cidade). */
export type ConsultaCEP = { cep: string; logradouro: string; bairro: string; complemento: string; cidade: string; uf: string; codigo_ibge: string };

export function normalizarCEP(r: Schemas["CEP"]): ConsultaCEP {
  return {
    cep: r.cep ?? "",
    logradouro: r.logradouro ?? "",
    bairro: r.bairro ?? "",
    complemento: r.complemento ?? "",
    cidade: r.cidade ?? "",
    uf: r.uf ?? "",
    codigo_ibge: r.codigo_ibge ?? "",
  };
}

/** Só o 404 é «não achou»; rede caída ou serviço fora não podem dizer que o CEP não existe (QUAL-41). Único texto da falha da consulta de CEP. */
export const msgFalhaCEP = (e: unknown) => (ehNaoEncontrado(e) ? "CEP não encontrado. Preencha o endereço." : msgErroSimples(e, "Não foi possível buscar o CEP. Tente novamente."));

/** Mesma cidade (sem diferença de caixa e espaços) e mesma UF. */
export const mesmaCidade = (atual: { cidade: string; uf: string }, cidade: string, uf: string) =>
  atual.cidade.trim().toLowerCase() === cidade.trim().toLowerCase() && atual.uf === uf;

export type OpcoesMesclarCEP = {
  /** Código do município ao trocar de cidade: «limpa» (padrão) zera para a pessoa escolher; «ibge» usa o código da consulta. */
  codigoAoTrocarCidade?: "limpa" | "ibge";
};

/** Sobrescreve o endereço da empresa com o CEP. Mantém `codigo_municipio` quando a cidade é a mesma. */
/** Nas mudanças que uma consulta vai aplicar: cidade trocada (ou ainda sem código) leva o código do IBGE dela; sem ele, o antigo sai. */
export function comCodigoDaCidade<M extends { cidade?: string; uf?: string; codigo_municipio?: string }>(atual: { cidade: string; uf: string; codigo_municipio: string }, m: M, ibge = ""): M {
  if (m.cidade === undefined && m.uf === undefined) return m;
  if (atual.codigo_municipio && mesmaCidade(atual, m.cidade ?? atual.cidade, m.uf ?? atual.uf)) return m;
  return { ...m, codigo_municipio: ibge };
}

export function mesclarConsultaCEP(d: DadosEmpresa, r: ConsultaCEP, o: OpcoesMesclarCEP = {}): DadosEmpresa {
  const trocouCidade = !mesmaCidade(d, r.cidade, r.uf);
  return {
    ...d,
    cep: r.cep,
    logradouro: r.logradouro,
    bairro: r.bairro,
    complemento: r.complemento,
    cidade: r.cidade,
    uf: r.uf,
    codigo_municipio: trocouCidade ? (o.codigoAoTrocarCidade === "ibge" ? r.codigo_ibge : "") : d.codigo_municipio,
  };
}
