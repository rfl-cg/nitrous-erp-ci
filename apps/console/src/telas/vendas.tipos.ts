export type Origem = "indicacao" | "site" | "anuncio" | "evento" | "contato_direto" | "outro";
export type Estagio = "novo" | "em_contato" | "proposta" | "fechado" | "perdido";
export type Interessado = {
  id: string; nome: string; contato?: string; telefone?: string; email?: string; origem: Origem; indicado_por_empresa_id?: string;
  indicado_por?: string; indicado_por_nome?: string; estagio: Estagio; valor_proposta?: string; observacao?: string; proximo_contato?: string;
  empresa_id?: string; empresa_nome?: string; criado_em: string; atualizado_em: string;
};
export type Interessados = {
  items: Interessado[]; total: number; page: number; per_page: number;
  contagem: { abertos: number; proposta: number; fechados: number; perdidos: number; indicados: number };
};
export type OrigemDoCliente = {
  empresa_id: string; empresa: string; situacao: string; criada_em: string; origem?: Origem; indicado_por?: string; indicacoes: number; interessado_id?: string;
};
export type OrigensPagina = { items: OrigemDoCliente[]; total: number; page: number; per_page: number };
export type CadastroPublico = { aberto: boolean; servidor_permite: boolean; chave_do_console: boolean };
