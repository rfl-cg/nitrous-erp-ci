// Contrato de /v1/plataforma/issues (CD-47).
export type IssueTipo = "erro" | "funcao" | "atualizacao" | "outro";
export type IssueOrigem = "sentry" | "ideia" | "revisao" | "verificacao" | "outra";
export type IssuePrioridade = "alta" | "media" | "baixa" | "";
export type IssueSituacao = "nova" | "em_construcao" | "em_producao" | "fechada";

export type IssueItem = {
  numero: number;
  titulo: string;
  tipo: IssueTipo;
  origem: IssueOrigem;
  prioridade: IssuePrioridade;
  situacao: IssueSituacao;
  lote?: number;
  criada_em: string;
  fechada_em?: string;
  url: string;
};

export type IssuesRegras = { sentry_abre_issue: boolean; sentry_configurado: boolean };

export type IssuesPagina = {
  configurado: boolean;
  disponivel: boolean;
  repo: string;
  atualizado_em?: string;
  truncada: boolean;
  itens: IssueItem[];
  total: number;
  pagina: number;
  por_pagina: number;
  resumo: { abertas: number; abertas_prioridade_alta: number; abertas_do_sentry: number; fechadas_7_dias: number; horas_para_fechar?: number; reabertas: number };
  serie: { dia: string; abertas: number; fechadas: number }[];
  regras: IssuesRegras;
};

export type IssueCriada = { numero: number; url: string };
