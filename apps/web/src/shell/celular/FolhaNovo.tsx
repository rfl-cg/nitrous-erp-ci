// CEL-01: «Criar novo». Só aparece o que a pessoa pode criar.
import { ArrowCircleDown, ArrowCircleUp, Camera, CaretRight, CheckSquare, FileText, Package, Receipt, SealCheck, ShoppingCart, UserPlus, type Icon } from "@phosphor-icons/react";
import { useCan } from "../../lib/session";
import { Folha } from "../../ui/celular/Folha";
import { CRIAR_NOVO } from "./barra-regras";
import { Elo, type Ir } from "./TelaMenu";

const ICONES: Record<string, Icon> = {
  venda: Receipt,
  orcamento: FileText,
  cliente: UserPlus,
  produto: Package,
  "conta-pagar": ArrowCircleUp,
  "conta-receber": ArrowCircleDown,
  compra: ShoppingCart,
  nota: SealCheck,
  tarefa: CheckSquare,
};

export default function FolhaNovo({ aberta, onFechar, ir, onDocumento }: { aberta: boolean; onFechar: () => void; ir: Ir; onDocumento?: () => void }) {
  const can = useCan();
  const acoes = CRIAR_NOVO.filter((a) => can(a.perm));
  return (
    <Folha aberta={aberta} titulo="Criar registro" onFechar={onFechar}>
      <ul className="cs-criar" data-testid="criar-novo">
        {acoes.map((a) => {
          const Icone = ICONES[a.id];
          return (
            <li key={a.id}>
              <Elo to={a.to} search={a.search} ir={ir} className="cs-criar-it" data-testid={`criar-${a.id}`}>
                <span className="cs-criar-ic">
                  <Icone aria-hidden="true" />
                </span>
                <span>{a.rotulo}</span>
              </Elo>
            </li>
          );
        })}
      </ul>
      {onDocumento && (
        <button type="button" className="cel-cartao cs-documento" onClick={onDocumento} data-testid="criar-ler-documento">
          <Camera aria-hidden="true" />
          <span className="cel-linha-texto">
            <span className="cel-linha-titulo">Ler documento</span>
            <span className="cel-linha-sec">Pedido por foto, PDF, planilha ou áudio</span>
          </span>
          <CaretRight className="cel-seta" aria-hidden="true" />
        </button>
      )}
    </Folha>
  );
}
