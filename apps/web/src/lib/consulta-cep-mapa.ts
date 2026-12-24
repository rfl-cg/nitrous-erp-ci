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
export const msgFalhaCEP = (e: unknown) => (ehNaoEncontrado(e) ? "CEP não encontrado. Preencha o endereço." : msgErroSimples(e, "Não foi possível buscar o CEP. Tente de novo."));

/** Mesma cidade (sem diferença de caixa e espaços) e mesma UF. */
export const mesmaCidade = (atual: { cidade: string; uf: string }, cidade: string, uf: string) =>
  atual.cidade.trim().toLowerCase() === cidade.trim().toLowerCase() && atual.uf === uf;

export type OpcoesMesclarCEP = {
  /** Código do município ao trocar de cidade: «limpa» (padrão) zera para a pessoa escolher; «ibge» usa o código da consulta. */
  codigoAoTrocarCidade?: "limpa" | "ibge";
};

/** Sobrescreve o endereço da empresa com o CEP. Mantém `codigo_municipio` quando a cidade é a mesma. */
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

/**
 * Ordem das consultas de CEP por campo (TD-04): cada `chave` (um endereço da lista, por exemplo) tem a sua sequência, então a resposta
 * de uma consulta só é descartada se OUTRA consulta MAIS NOVA da MESMA chave já saiu. Consultas de chaves diferentes não se atropelam
 * (sair do CEP do endereço 2 antes de o do endereço 1 responder não perde o preenchimento do 1). Pura, para o teste rodar no Node.
 */
export function criarSequenciaCEP() {
  const ultima = new Map<string, number>();
  let contador = 0;
  return {
    /** Abre uma consulta da `chave`; devolve o número dela. */
    abrir(chave: string): number {
      const n = ++contador;
      ultima.set(chave, n);
      return n;
    },
    /** A consulta `n` da `chave` ainda é a mais nova da chave? */
    atual(chave: string, n: number): boolean {
      return ultima.get(chave) === n;
    },
  };
}
