// ALT-01b: o chip «Alternativas com saldo» da venda (ALT-01) no catálogo do campo; «Ver» abre a folha do alternativo.
import { useMemo } from "react";
import { escopoDe } from "../../lib/offline/armazem";
import { useMe } from "../../lib/session";
import AlternativasDaLinha from "../vendas/alternativas";
import { alternativasDoCampo } from "./alternativas-campo";

export function ChipAlternativas({ itemId, quantidade, nome, onVer }: { itemId: string; quantidade: number; nome: string; onVer: (alternativoId: string, codigo: string) => void }) {
  const { data: me } = useMe();
  const escopo = useMemo(() => (me ? escopoDe(me) : undefined), [me]);
  if (!escopo) return null;
  return <AlternativasDaLinha itemId={itemId} quantidade={quantidade} nome={nome} travado={false} trocar={onVer} buscar={(q) => alternativasDoCampo(escopo, itemId, q)} acao={{ rotulo: "Ver", aria: "Ver" }} />;
}
