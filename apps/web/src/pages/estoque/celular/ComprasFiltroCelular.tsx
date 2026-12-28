// Folha «Filtrar compras» no celular (CEL-10, desenho `filtro`).
import { useState } from "react";
import { useCentros, useLojas } from "../../../lib/listas-apoio";
import { OQUE } from "../../../lib/nomes-apoio";
import { FolhaDeFiltros } from "../../../ui/celular/Folha";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { ErroApoio } from "../../../ui/ErroCarregar";
import { ItemFiltro } from "../../../ui/ItemFiltro";
import { Field, Select } from "../../../ui/ui";
import { TIPOC, type RotaCompra } from "../comprasRegras";
import { estadoInicialCompras, type EstadoListaCompras } from "./comprasFiltros";
import { atalhosDePeriodo, dataBRd, useSituacoes } from "../comum";
import "../estoque.css";
import "./compras-celular.css";

const PERSONALIZADO = "Personalizado";

type Props = {
  rota: RotaCompra;
  atrasadas: boolean;
  estado: EstadoListaCompras;
  onFechar: () => void;
  aoAplicar: (e: EstadoListaCompras) => void;
};

export function ComprasFiltroCelular({ rota, atrasadas, estado, onFechar, aoAplicar }: Props) {
  const cfg = TIPOC[rota];
  const situacoes = useSituacoes();
  const centros = useCentros();
  const lojas = useLojas();
  const [r, setR] = useState<EstadoListaCompras>(estado);
  const muda = (m: Partial<EstadoListaCompras>) => setR((x) => ({ ...x, ...m }));

  const atalhos = atalhosDePeriodo(true).map((o) => ({ l: o.l, p: o.p() }));
  const doAtalho = atalhos.find((a) => a.p.de === r.periodo.de && a.p.ate === r.periodo.ate)?.l;
  const [personalizado, setPersonalizado] = useState(!doAtalho);
  const [de, setDe] = useState(r.periodo.de);
  const [ate, setAte] = useState(r.periodo.ate);
  const [erro, setErro] = useState("");

  const aplicar = () => {
    setErro("");
    if (personalizado) {
      if (!de !== !ate) {
        setErro("Informe a data inicial e a data final do período.");
        return;
      }
      const periodo = de ? { de, ate, rotulo: `${dataBRd(de)} a ${dataBRd(ate)}` } : { de: "", ate: "", rotulo: "Todo o período" };
      aoAplicar({ ...r, periodo });
      return;
    }
    aoAplicar(r);
  };

  return (
    <FolhaDeFiltros
      aberta
      titulo="Filtrar compras"
      onFechar={onFechar}
      onLimpar={() => {
        const limpo = { ...estadoInicialCompras(atrasadas, ""), q: r.q };
        setR(limpo);
        setPersonalizado(false);
        setDe(limpo.periodo.de);
        setAte(limpo.periodo.ate);
        setErro("");
      }}
      onAplicar={aplicar}
      rotuloAplicar="Exibir compras"
    >
      <div className="cmp-filtros">
        {!r.soAtrasadas && (
          <div className="cmp-grupo">
            <span className="cmp-rotulo" aria-hidden="true">Período</span>
            <Pilulas
              rotulo="Período"
              opcoes={[...atalhos.map((a) => ({ valor: a.l, rotulo: a.l })), { valor: PERSONALIZADO, rotulo: PERSONALIZADO }]}
              valor={personalizado ? PERSONALIZADO : (doAtalho ?? null)}
              aoEscolher={(v) => {
                setPersonalizado(v === PERSONALIZADO);
                const p = atalhos.find((a) => a.l === v)?.p;
                if (!p) return;
                muda({ periodo: p });
                setDe(p.de);
                setAte(p.ate);
              }}
            />
            {personalizado && (
              <div className="cmp-par">
                <Field label="De">
                  <input type="date" value={de} onChange={(e) => setDe(e.target.value)} aria-label="De" />
                </Field>
                <Field label="Até">
                  <input type="date" value={ate} onChange={(e) => setAte(e.target.value)} aria-label="Até" />
                </Field>
              </div>
            )}
          </div>
        )}
        <div className="cmp-grupo">
          <span className="cmp-rotulo" aria-hidden="true">Situação</span>
          <Pilulas
            rotulo="Situação"
            opcoes={(situacoes.data ?? []).map((s) => ({ valor: s.id, rotulo: s.nome }))}
            valor={r.sit || null}
            aoEscolher={(v) => muda({ sit: v === r.sit ? "" : v })}
          />
        </div>
        <div className="cmp-grupo">
          <span className="cmp-rotulo">{cfg.tipo === "produto" ? "Produto" : "Serviço"}</span>
          <ItemFiltro rotulo={cfg.tipo === "produto" ? "Produto" : "Serviço"} tipo={cfg.tipo} valor={r.produto?.id} nome={r.produto?.nome} aoEscolher={(produto) => muda({ produto })} aoLimpar={() => muda({ produto: null })} />
        </div>
        {(lojas.data ?? []).length > 1 && (
          <Field label="Loja">
            <Select
              value={r.loja}
              onChange={(e) => muda({ loja: e.target.value })}
              placeholder="Todas as lojas"
              options={(lojas.data ?? []).map((l) => ({ value: l.id, label: l.nome }))}
              aria-label="Loja"
            />
          </Field>
        )}
        {(centros.data ?? []).length > 0 && (
          <Field label="Centro de custo">
            <Select
              value={r.cc}
              onChange={(e) => muda({ cc: e.target.value })}
              placeholder="Todos os centros de custo"
              options={(centros.data ?? []).map((c) => ({ value: c.id, label: c.nome }))}
              aria-label="Centro de custo"
            />
          </Field>
        )}
        <ErroApoio consultas={[[situacoes, OQUE.situacoes], [centros, OQUE.centros], [lojas, OQUE.lojas]]} />
        {erro && <p className="cmp-erro" role="alert">{erro}</p>}
      </div>
    </FolhaDeFiltros>
  );
}
