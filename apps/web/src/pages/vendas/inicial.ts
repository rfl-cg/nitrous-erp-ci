import type { Linha } from "./blocos";
import { apagar, gravarJson, lerJson } from "../../lib/armazenamento";

/**
 * Pedido que outra tela entrega ao formulário completo (`/orcamentos/novo?de=campo`): o «Ver formulário completo» do
 * Modo vendedor. Fica no `sessionStorage` só durante a viagem; o formulário lê, preenche e limpa ao salvar.
 */
export type PedidoInicial = {
  cliente: { id: string; nome: string } | null;
  linhas: Linha[];
  desconto: string;
  desconto_tipo: "valor" | "percentual";
  observacoes: string;
  frete?: string;
  cupom?: string;
  observacoes_internas?: string;
  pagamento: { condicao: "sem" | "avista" | "parcelado"; parcelas: { vencimento: string; valor: string; forma_id?: string | null; observacao: string }[] };
};

const CHAVE = "nitrous:pedido-inicial";

export function entregarInicial(p: PedidoInicial) {
  gravarJson("sessao", CHAVE, p); // sem armazenamento: o formulário abre vazio
}

export function lerInicial(): PedidoInicial | null {
  return lerJson("sessao", CHAVE, null, (v): v is PedidoInicial => typeof v === "object" && Array.isArray((v as PedidoInicial).linhas));
}

export function limparInicial() {
  apagar("sessao", CHAVE);
}
