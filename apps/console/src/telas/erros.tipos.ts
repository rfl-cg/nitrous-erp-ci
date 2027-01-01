// Respostas das rotas de detalhe de «Erros e desempenho» (CD-48). A resposta base da tela continua em ../tipos.

import type { IssueSituacao } from "./issues.tipos";

export type ErroOrigem = "api" | "interface" | "tarefas";

export type IssueLigada = { numero: number; url: string; situacao?: IssueSituacao };

export type ProblemaErro = {
  codigo: string;
  titulo: string;
  local: string;
  eventos: number;
  usuarios_afetados: number;
  visto_por_ultimo: string;
  link?: string;
  origem: ErroOrigem;
  versao?: string;
  empresas?: number;
  issue?: IssueLigada;
  empresas_mais: boolean;
  /** a leitura falhou: diferente de a etiqueta não existir */
  versao_falhou: boolean;
  empresas_falhou: boolean;
  /** preenchidas quando o valor é de uma leitura anterior */
  versao_lida_em?: string;
  empresas_lida_em?: string;
  issue_nao_consultada: boolean;
};

export type ErrosProblemas = {
  configurado: boolean;
  disponivel: boolean;
  total: number;
  itens: ProblemaErro[];
  versao_visivel: boolean;
  empresas_visivel: boolean;
  issues_configurado: boolean;
  tarefas_incompleta: boolean;
};

// série ausente = não informada (nunca zero)
export type ErrosPorDia = { visivel: boolean; disponivel: boolean; atualizado_em?: string; dias: string[]; api?: number[]; interface?: number[] };

export type ProblemaDetalhe = ProblemaErro & {
  versao_visivel: boolean;
  empresas_visivel: boolean;
  empresas_nomes: string[];
  evento_disponivel: boolean;
  evento_em?: string;
  requisicao_id?: string;
  tarefa?: string;
};
