// CEL-05: o lote do produto na folha dele, no celular. É a mesma peça e a mesma sugestão (FEFO ou FIFO) da linha do
// formulário completo (`estoque/loteComum`); sem escolha, o sistema usa o que vence primeiro.
import { useState } from "react";
import { EscolherLote, LoteDaLinha, useSugestaoLotes, type LoteEscolha } from "../../estoque/loteComum";
import "./pedido-celular.css";

export default function LoteDoProduto({ itemId, nome, quantidade, lotes, onLotes }: { itemId: string; nome: string; quantidade: string; lotes?: LoteEscolha[]; onLotes: (l: LoteEscolha[]) => void }) {
  const [aberto, setAberto] = useState(false);
  const [controla, setControla] = useState(false);
  // erro-silencioso: quem não respondeu não diz se o produto controla lote; o sistema escolhe o lote ao gravar
  const sug = useSugestaoLotes(itemId, quantidade, true);
  if (sug.data && sug.data.controla !== controla) setControla(sug.data.controla);
  if (!controla && !lotes?.length) return null;
  return (
    <div className="cc-lote">
      <LoteDaLinha l={{ item_id: itemId, nome, quantidade, lotes }} travado={false} abrir={() => setAberto(true)} />
      {aberto && <EscolherLote open onClose={() => setAberto(false)} itemId={itemId} nome={nome} quantidade={quantidade} inicial={lotes} onUsar={onLotes} />}
    </div>
  );
}
