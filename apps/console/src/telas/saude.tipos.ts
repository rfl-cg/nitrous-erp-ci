// CD-38: saúde dos clientes (GET /plataforma/clientes/saude e o histórico de contatos).
export type Faixa = "boa" | "atencao" | "risco";
export type ClienteSaude = {
  empresa_id: string; empresa: string; situacao: "teste" | "ativa"; criada_em: string; nota: number; faixa: Faixa; motivos: string[];
  ultimo_acesso?: string; proxima_acao?: string; ultimo_contato_em?: string; proximo_contato?: string;
};
export type SaudeDosClientes = {
  items: ClienteSaude[]; total: number; page: number; per_page: number;
  contagem: { hoje: number; risco: number; todos: number };
  regras: { motivo: string; pontos: number }[];
};
export type Contato = { id: string; resumo: string; proximo_contato?: string; autor: string; criado_em: string };
export type ContatosPagina = { items: Contato[]; total: number; page: number; per_page: number };
