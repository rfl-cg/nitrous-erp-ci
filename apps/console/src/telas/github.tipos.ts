// Resposta de GET /v1/plataforma/github (api/internal/plataforma/github_painel.go).
export type Leitura = { configurado: boolean; disponivel: boolean; atualizado_em?: string; falta: string[] };
export type Rodada = {
  id: number; nome: string; fluxo: string; ramo: string;
  estado: "na_fila" | "em_andamento" | "aprovada" | "com_falha" | "cancelada" | "outra";
  partes_total: number; partes_aprovadas: number; falhas: string[]; iniciada_em: string; duracao_segundos: number; link?: string; pode_repetir: boolean;
};
export type RepoTeste = Leitura & { repositorio: string; link: string; vagas_em_uso: number; vagas_parcial: boolean; vagas: number; rodadas: Rodada[]; rodadas_em_andamento: number };
export type Completa = { repositorio: string; nome: string; em: string; duracao_segundos: number; aprovada: boolean; partes_total: number; partes_aprovadas: number; link?: string };
export type Painel = {
  repositorio: string;
  link?: string;
  commits: Leitura & { itens: { titulo: string; em: string; link?: string }[] };
  pull_requests: Leitura & { itens: { numero: number; titulo: string; ramo: string; rascunho: boolean; atualizado_em: string; link?: string }[]; mais: boolean };
  ramos: Leitura & { itens: { nome: string; link?: string }[]; mais: boolean };
  issues: Leitura & { total?: number; link?: string };
  testes: Leitura;
  repositorios_de_teste: RepoTeste[];
  rodadas_completas: Completa[];
  copia: { configurado: boolean; disponivel: boolean; falta: string[]; arquivo?: string; em?: string; atrasada: boolean };
};
