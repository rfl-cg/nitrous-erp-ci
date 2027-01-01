// CEL-01: o que o Modo vendedor acrescenta ao Menu (o «Mais» de antes): «Meu dia» e as telas de venda fora da loja.
// Vale nas duas cascas do celular, para quem pode usar essas telas; o que já está na barra não se repete aqui.
import { Barcode, ClipboardText, MapPin, Package, Presentation, Tag, Truck } from "@phosphor-icons/react";
import { lazy, Suspense } from "react";
import { useCan, useMe } from "../../lib/session";
import { Secao } from "../../ui/celular/Secao";
import { Spinner } from "../../ui/ui";
import { PERM_CAMPO, podeEntregar } from "../modo-campo";
import { LinhaDeTela, type Ir } from "./TelaMenu";
import "../../pages/campo/campo.css";

const MaisMeuDia = lazy(() => import("../../pages/campo/MaisMeuDia"));

export default function MenuVendaExterna({ ir, naBarra }: { ir: Ir; /** Endereços que a barra de baixo já abre. */ naBarra: readonly string[] }) {
  const { data: me } = useMe();
  const can = useCan();
  const vende = can(PERM_CAMPO);
  const entrega = podeEntregar(me);
  const telas = [
    vende && { to: "/campo", testid: "campo-catalogo", icone: Package, rotulo: "Catálogo de venda" },
    vende && { to: "/campo/rascunhos", testid: "campo-pedidos", icone: ClipboardText, rotulo: "Pedidos do aparelho" },
    can("estoque.contagens.contar") && { to: "/campo/contagem", testid: "campo-contagem", icone: Barcode, rotulo: "Contagem de estoque" },
    can("prospeccao.ver") && { to: "/campo/prospeccao", testid: "campo-prospeccao", icone: MapPin, rotulo: "Prospecção" },
    can("precos.concorrentes.ver") && { to: "/campo/precos", testid: "campo-precos-link", icone: Tag, rotulo: "Preços dos concorrentes" },
    entrega && { to: "/campo/entregas", testid: "campo-mais-entregas", icone: Truck, rotulo: "Entregas" },
    vende && { to: "/campo/cliente", testid: "campo-ao-cliente", icone: Presentation, rotulo: "Catálogo para o cliente" },
  ].filter((t) => !!t && !naBarra.includes(t.to)) as { to: string; testid: string; icone: typeof Package; rotulo: string }[];
  return (
    <>
      {(can("rotas.visitar") || can("agenda.ver")) && (
        <Secao titulo="Meu dia">
          <Suspense fallback={<Spinner />}>
            <MaisMeuDia />
          </Suspense>
        </Secao>
      )}
      {telas.length > 0 && (
        <Secao titulo="Venda externa">
          <ul className="cel-cartao cel-lista">
            {telas.map((t) => (
              <LinhaDeTela key={t.to} rotulo={t.rotulo} to={t.to} ir={ir} icone={t.icone} testid={t.testid} />
            ))}
          </ul>
        </Secao>
      )}
    </>
  );
}
