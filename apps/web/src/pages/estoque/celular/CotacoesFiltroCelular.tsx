// Folha «Filtrar cotações» no celular (CEL-10, desenho `filtro`).
import { useState } from "react";
import { useLojas } from "../../../lib/listas-apoio";
import { OQUE } from "../../../lib/nomes-apoio";
import { FolhaDeFiltros } from "../../../ui/celular/Folha";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { ErroApoio } from "../../../ui/ErroCarregar";
import { FornecedorFiltro } from "../../../ui/FornecedorFiltro";
import { ItemFiltro } from "../../../ui/ItemFiltro";
import { Field, Select } from "../../../ui/ui";
import { atalhosDePeriodo, dataBRd, periodoDoMes } from "../comum";
import type { BuscaCotacoesUrl, EstadoListaCotacoes } from "../cotacoesRegras";
import "../estoque.css";
import "./compras-celular.css";

const PERSONALIZADO = "Personalizado";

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

  const periodoAtual = r.escolhido ?? periodoDoMes();
  const atalhos = atalhosDePeriodo(true).map((o) => ({ l: o.l, p: o.p() }));
  const doAtalho = atalhos.find((a) => a.p.de === periodoAtual.de && a.p.ate === periodoAtual.ate)?.l;
  const [personalizado, setPersonalizado] = useState(!doAtalho);
  const [de, setDe] = useState(periodoAtual.de);
  const [ate, setAte] = useState(periodoAtual.ate);
  const [erro, setErro] = useState("");

  const aplicar = () => {
    setErro("");
    if (personalizado) {
      if (!de !== !ate) {
        setErro("Informe a data inicial e a data final do período.");
        return;
      }
      const escolhido = de ? { de, ate, rotulo: `${dataBRd(de)} a ${dataBRd(ate)}` } : { de: "", ate: "", rotulo: "Todo o período" };
      aoAplicar({ ...r, escolhido });
      return;
    }
    aoAplicar(r);
  };

  return (
    <FolhaDeFiltros
      aberta
      titulo="Filtrar cotações"
      onFechar={onFechar}
      onLimpar={() => {
        setR({ escolhido: null, numero: r.numero, prazoEscolhido: "", produto: null, loja: "", resp: "", forn: null });
        setPersonalizado(false);
        const padrao = periodoDoMes();
        setDe(padrao.de);
        setAte(padrao.ate);
        setErro("");
      }}
      onAplicar={aplicar}
      rotuloAplicar="Exibir cotações"
    >
      <div className="cmp-filtros">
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
              muda({ escolhido: p });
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
