// Folha «Filtrar cotações» no celular (CEL-10, desenho `filtro`).
import { useState } from "react";
import { useLojas } from "../../../lib/listas-apoio";
import { OQUE } from "../../../lib/nomes-apoio";
import { FolhaDeFiltros } from "../../../ui/celular/Folha";
import { PERIODO_INCOMPLETO, usePeriodoDaFolha } from "../../../ui/celular/PeriodoDaFolha";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { ErroApoio } from "../../../ui/ErroCarregar";
import { FornecedorFiltro } from "../../../ui/FornecedorFiltro";
import { ItemFiltro } from "../../../ui/ItemFiltro";
import { Field, Select } from "../../../ui/ui";
import { periodoDoMes } from "../comum";
import type { BuscaCotacoesUrl, EstadoListaCotacoes } from "../cotacoesRegras";
import "../estoque.css";
import "./compras-celular.css";

type Props = {
  estado: EstadoListaCotacoes;
  buscaUrl: BuscaCotacoesUrl;
  onFechar: () => void;
  aoAplicar: (e: EstadoListaCotacoes) => void;
};

export function CotacoesFiltroCelular({ estado, buscaUrl, onFechar, aoAplicar }: Props) {
  const lojas = useLojas();
  const [r, setR] = useState<EstadoListaCotacoes>(estado);
  const muda = (m: Partial<EstadoListaCotacoes>) => setR((x) => ({ ...x, ...m }));

  const periodo = usePeriodoDaFolha(r.escolhido ?? periodoDoMes(), (p) => muda({ escolhido: p }), "cmp");
  const [erro, setErro] = useState("");

  const aplicar = () => {
    setErro("");
    const d = periodo.digitado();
    if (d === null) return setErro(PERIODO_INCOMPLETO);
    aoAplicar(d ? { ...r, escolhido: d } : r);
  };

  return (
    <FolhaDeFiltros
      aberta
      titulo="Filtrar cotações"
      onFechar={onFechar}
      onLimpar={() => {
        setR({ escolhido: null, numero: r.numero, prazoEscolhido: "", produto: null, loja: "", resp: "", forn: null });
        periodo.limpar(periodoDoMes());
        setErro("");
      }}
      onAplicar={aplicar}
      rotuloAplicar="Exibir cotações"
    >
      <div className="cmp-filtros">
        {periodo.bloco}
        <div className="cmp-grupo">
          <span className="cmp-rotulo" aria-hidden="true">Respostas</span>
          <Pilulas
            rotulo="Respondido"
            opcoes={[
              { valor: "", rotulo: "Todas" },
              { valor: "sim", rotulo: "Todos responderam" },
              { valor: "nao", rotulo: "Resposta pendente" },
            ]}
            valor={r.resp}
            aoEscolher={(resp) => muda({ resp })}
          />
        </div>
        <div className="cmp-grupo">
          <span className="cmp-rotulo">Fornecedor</span>
          <FornecedorFiltro valor={r.forn?.id} nome={r.forn?.nome} placeholder="Nome ou CNPJ" detalhe="nenhum" aoEscolher={(p) => muda({ forn: { id: p.id, nome: p.nome } })} aoLimpar={() => muda({ forn: null })} />
        </div>
        <div className="cmp-grupo">
          <span className="cmp-rotulo">Produto</span>
          <ItemFiltro valor={r.produto?.id} nome={r.produto?.nome} aoEscolher={(produto) => muda({ produto })} aoLimpar={() => muda({ produto: null })} />
        </div>
        {!buscaUrl.prazo && (
          <Field label="Prazo de entrega">
            <input type="date" value={r.prazoEscolhido} onChange={(e) => muda({ prazoEscolhido: e.target.value })} aria-label="Prazo de entrega" />
          </Field>
        )}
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
        <ErroApoio consultas={[[lojas, OQUE.lojas]]} />
        {erro && <p className="cmp-erro" role="alert">{erro}</p>}
      </div>
    </FolhaDeFiltros>
  );
}
