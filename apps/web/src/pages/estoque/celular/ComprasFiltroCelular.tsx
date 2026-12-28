// Folha «Filtrar compras» no celular (CEL-10, desenho `filtro`).
import { useState } from "react";
import { useCentros, useLojas } from "../../../lib/listas-apoio";
import { OQUE } from "../../../lib/nomes-apoio";
import { FolhaDeFiltros } from "../../../ui/celular/Folha";
import { PERIODO_INCOMPLETO, usePeriodoDaFolha } from "../../../ui/celular/PeriodoDaFolha";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { ErroApoio } from "../../../ui/ErroCarregar";
import { ItemFiltro } from "../../../ui/ItemFiltro";
import { Field, Select } from "../../../ui/ui";
import { TIPOC, type RotaCompra } from "../comprasRegras";
import { estadoInicialCompras, type EstadoListaCompras } from "./comprasFiltros";
import { useSituacoes } from "../comum";
import "../estoque.css";
import "./compras-celular.css";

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

  const periodo = usePeriodoDaFolha(r.periodo, (p) => muda({ periodo: p }), "cmp");
  const [erro, setErro] = useState("");

  const aplicar = () => {
    setErro("");
    const d = periodo.digitado();
    if (d === null) return setErro(PERIODO_INCOMPLETO);
    aoAplicar(d ? { ...r, periodo: d } : r);
  };

  return (
    <FolhaDeFiltros
      aberta
      titulo="Filtrar compras"
      onFechar={onFechar}
      onLimpar={() => {
        const limpo = { ...estadoInicialCompras(atrasadas, ""), q: r.q };
        setR(limpo);
        periodo.limpar(limpo.periodo);
        setErro("");
      }}
      onAplicar={aplicar}
      rotuloAplicar="Exibir compras"
    >
      <div className="cmp-filtros">
        {!r.soAtrasadas && periodo.bloco}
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
