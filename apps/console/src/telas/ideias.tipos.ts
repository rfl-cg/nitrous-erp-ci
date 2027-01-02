import type { MelhoriaDetalhe } from "../tipos";

export type IdeiaColuna = "sugerida" | "em_analise" | "aprovada" | "em_construcao" | "no_ar" | "descartada";
export type IdeiaEstado = "sugerida" | "em_analise" | "aprovada" | "descartada";
export type IdeiaNivel = "baixo" | "medio" | "alto" | "";

export type Ideia = {
  id: string; titulo: string; coluna: IdeiaColuna; esforco: IdeiaNivel; valor: IdeiaNivel; empresas: number; origem: "console" | "github";
  issue?: number; url?: string; tem_imagem: boolean; tem_audio: boolean; issue_encerrada: boolean; versao: number; criada_em: string; issue_ja_existia?: boolean;
};

export type IdeiasQuadro = { configurado: boolean; disponivel: boolean; repo: string; atualizado_em?: string; truncada: boolean; leitura_truncada: boolean; itens: Ideia[] };

export type IdeiaPrevia = { titulo: string; corpo: string; marca: string; codigo: string };

export type IdeiaEmpresa = { id: string; nome: string };

export type IdeiaDetalhe = Ideia & {
  texto: string; imagem?: string; audio?: string; quem_pediu: IdeiaEmpresa[];
  respostas: MelhoriaDetalhe["lista_comentarios"]; respostas_disponiveis: boolean; previa?: IdeiaPrevia;
};
