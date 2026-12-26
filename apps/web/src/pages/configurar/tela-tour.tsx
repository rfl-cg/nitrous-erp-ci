import { ArrowRight, CurrencyCircleDollar, ChartBar, House, MagnifyingGlass, Package, Plus, ShoppingCart, UsersThree } from "@phosphor-icons/react";
import { useRef, useState, type ReactNode } from "react";
import { Button } from "../../ui/ui";
import { Rodape, type Ctx } from "./comum";
import "./finais.css";

const CARTOES: { titulo: string; texto: ReactNode; arte: ReactNode }[] = [
  {
    titulo: "O dock leva a tudo",
    texto: "Passe o mouse ou toque num módulo: as telas dele abrem na hora.",
    arte: <div className="cfg-art-dock"><span className="on"><House className="ic" /></span><span><ShoppingCart className="ic" /></span><span><Package className="ic" /></span><span><CurrencyCircleDollar className="ic" /></span><span><ChartBar className="ic" /></span></div>,
  },
  {
    titulo: "Ctrl K acha qualquer coisa",
    texto: "Cliente, produto, pedido ou tela: digite e aperte Enter.",
    arte: <div className="cfg-art-k"><div className="q"><MagnifyingGlass className="ic" />nova venda<kbd>Ctrl K</kbd></div><div className="on"><Plus className="ic" />Nova venda</div><div><UsersThree className="ic" />Clientes › Novo</div></div>,
  },
  {
    titulo: "Pergunte ao Assistente",
    texto: "Ele responde com os seus números e faz tarefas por você.",
    arte: <div className="cfg-art-ai"><span className="m">Quanto vendi ontem?</span><span className="a">R$ 4.820 em 37 vendas, 12% acima da terça passada.</span></div>,
  },
  {
    titulo: "Atalhos para ir rápido",
    texto: <>Aperte <kbd>?</kbd> em qualquer tela para ver a lista.</>,
    arte: <div className="cfg-art-sc"><kbd>N</kbd><span>Novo na tela aberta</span><kbd>/</kbd><span>Buscar na lista</span><kbd>?</kbd><span>Ver todos os atalhos</span></div>,
  },
];

/** 13 · Quatro cartões que deslizam (botões, pontos ou arrastando o dedo). Pode ser pulado como qualquer passo. */
export function TelaTour({ ctx }: { ctx: Ctx }) {
  const [i, setI] = useState(0);
  const inicio = useRef<number | null>(null);
  const ultimo = i === CARTOES.length - 1;
  const ir = (n: number) => setI(Math.min(CARTOES.length - 1, Math.max(0, n)));

  return (
    <section className="cfg-scr" data-s="tour">
      <div className="cfg-body">
        <h1 tabIndex={-1} data-cfg-titulo>Quatro coisas que fazem diferença</h1>
        <div className="cfg-tour" aria-roledescription="carrossel" data-testid="cfg-tour"
          onPointerDown={(e) => { inicio.current = e.clientX; }}
          onPointerCancel={() => { inicio.current = null; }}
          onPointerUp={(e) => {
            if (inicio.current === null) return;
            const d = e.clientX - inicio.current;
            inicio.current = null;
            if (Math.abs(d) > 40) ir(i + (d < 0 ? 1 : -1));
          }}>
          <div className="cfg-tour-trk" style={{ transform: `translateX(${-100 * i}%)` }}>
            {CARTOES.map((c, n) => (
              <div className="cfg-tc" key={c.titulo} aria-label={`${n + 1} de ${CARTOES.length}`} role="group" aria-hidden={n !== i}>
                <div className="cfg-tc-art" aria-hidden="true">{c.arte}</div>
                <h2>{c.titulo}</h2>
                <p>{c.texto}</p>
              </div>
            ))}
          </div>
        </div>
        <div className="cfg-tdots">
          {CARTOES.map((c, n) => <button key={c.titulo} type="button" aria-label={`Ver ${n + 1}: ${c.titulo}`} aria-current={n === i} onClick={() => ir(n)}><i /></button>)}
        </div>
      </div>
      <Rodape ctx={ctx}>
        <span className="grow" />
        <Button type="button" className="primary xl" carregando={ultimo && ctx.ocupado} onClick={() => (ultimo ? void ctx.continuar() : ir(i + 1))} data-testid="cfg-continuar">{ultimo ? "Entendi" : "Próxima"}<ArrowRight className="ic arr" weight="bold" /></Button>
      </Rodape>
    </section>
  );
}
