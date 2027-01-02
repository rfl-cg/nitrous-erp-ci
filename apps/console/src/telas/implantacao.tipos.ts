export type PassoDeImplantacao = { id: string; titulo: string; feito: boolean };
export type ClienteEmImplantacao = {
  empresa_id: string; empresa: string; situacao: "teste" | "ativa"; criada_em: string; feitos: number; total: number;
  parou_em?: string; parou_em_id?: string; passos: PassoDeImplantacao[]; ultimo_contato_em?: string;
};
export type ImplantacaoDosClientes = {
  items: ClienteEmImplantacao[]; total: number; page: number; per_page: number; pendentes: number; concluidas: number;
  paradas: { id: string; titulo: string; empresas: number }[];
};
