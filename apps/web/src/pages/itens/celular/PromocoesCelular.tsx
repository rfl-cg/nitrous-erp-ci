// CEL-09B: promoções, cupons e valor resultante no celular. Consultas, gravações, permissões e janelas são as do computador.
import { Plus, Trash } from "@phosphor-icons/react";
import type { ReactNode } from "react";
import { useEstadoDaTela } from "../../../lib/estado-da-tela";
import { brl } from "../../../lib/format";
import { msgErroLeitura } from "../../../lib/erro";
import { LinhaProduto } from "../../../ui/LinhaProduto";
import { FolhaDeFiltros } from "../../../ui/celular/Folha";
import { BuscaCelular } from "../../../ui/celular/ListaCelular";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { Microfone } from "../../../ui/Microfone";
import { Button, Empty, Field, Input, Select } from "../../../ui/ui";
import { BuscaItem } from "../../estoque/comum";
import { CorpoCupons, CorpoPromocoes, FormularioCupom, FormularioPromocao, SITUACOES, TIPOS, useCupons, usePromocoes, useSimulador } from "../Promocoes";
import TelaItensCel from "./TelaItensCel";

type Aba = "promocoes" | "cupons" | "simular";
type Props = { abas: ReactNode; explicacao: string };

const TITULO = "Promoções e cupons";
const SITUACOES_DO_CUPOM = [
  { valor: "", rotulo: "Todos" },
  { valor: "vigente", rotulo: "Vigentes" },
  { valor: "esgotado", rotulo: "Esgotados" },
  { valor: "agendado", rotulo: "Agendados" },
  { valor: "encerrado", rotulo: "Encerrados" },
  { valor: "inativo", rotulo: "Inativos" },
];

function Promocoes({ abas, explicacao }: Props) {
  const st = usePromocoes();
  const [filtros, setFiltros] = useEstadoDaTela("promo-folha", false);
  return (
    <TelaItensCel
      nome="promocoes"
      titulo={TITULO}
      abas={abas}
    >
      {st.podeCriar && (
        <Button type="button" className="primary cel-bt largo" data-testid="nova-promocao" onClick={() => void st.novo()}>
          <Plus aria-hidden="true" className="ic" />
          Nova promoção
        </Button>
      )}
      <BuscaCelular rotulo="Buscar promoção" valor={st.q} aoMudar={(v) => (st.setQ(v), st.setPagina(1))} ditado={<Microfone aoTexto={(t) => (st.setQ(t), st.setPagina(1))} />} aoFiltrar={() => setFiltros(true)} filtrosAtivos={st.tipo ? 1 : 0} />
      <div className="pr-pilulas">
        <Pilulas rotulo="Situação da promoção" valor={st.situacao} aoEscolher={(v) => (st.setSituacao(v), st.setPagina(1))} opcoes={[{ valor: "", rotulo: "Todas" }, ...SITUACOES.map((s) => ({ valor: s.value, rotulo: s.label }))]} />
      </div>
      <p className="pr-resumo">{explicacao}</p>
      <CorpoPromocoes st={st} />
      <FolhaDeFiltros aberta={filtros} onFechar={() => setFiltros(false)} onLimpar={() => (st.setTipo(""), st.setPagina(1))} onAplicar={() => setFiltros(false)}>
        <Field label="Tipo">
          <Select value={st.tipo} placeholder="Todos" onChange={(e) => (st.setTipo(e.target.value), st.setPagina(1))} options={TIPOS} aria-label="Tipo da promoção" />
        </Field>
      </FolhaDeFiltros>
      <FormularioPromocao st={st} />
      {st.node}
    </TelaItensCel>
  );
}

function Cupons({ abas, explicacao }: Props) {
  const st = useCupons();
  return (
    <TelaItensCel
      nome="cupons"
      titulo={TITULO}
      abas={abas}
    >
      {st.podeCriar && (
        <Button type="button" className="primary cel-bt largo" data-testid="novo-cupom" onClick={() => void st.novo()}>
          <Plus aria-hidden="true" className="ic" />
          Novo cupom
        </Button>
      )}
      <BuscaCelular rotulo="Buscar cupom" valor={st.q} aoMudar={(v) => (st.setQ(v), st.setPagina(1))} ditado={<Microfone aoTexto={(t) => (st.setQ(t), st.setPagina(1))} />} />
      <div className="pr-pilulas">
        <Pilulas rotulo="Situação do cupom" valor={st.situacao} aoEscolher={(v) => (st.setSituacao(v), st.setPagina(1))} opcoes={SITUACOES_DO_CUPOM} />
      </div>
      <p className="pr-resumo">{explicacao}</p>
      <CorpoCupons st={st} />
      <FormularioCupom st={st} />
      {st.node}
    </TelaItensCel>
  );
}

function ValorResultante({ abas }: Props) {
  const { linhas, setLinhas, idsLinhas, cupom, setCupom, data, setData, sim, r } = useSimulador();
  return (
    <TelaItensCel nome="valor-resultante" titulo={TITULO} abas={abas}>
      <div className="pr-bloco" data-testid="simulador">
        <div className="f">
          <span>Produto</span>
          <BuscaItem uso="venda" placeholder="Buscar produto por nome ou código" onPick={(s) => setLinhas([...linhas, { item_id: s.id, nome: s.nome, quantidade: "1", foto_id: s.foto_id }])} />
        </div>
        <Field label="Cupom">
          <Input value={cupom} onChange={(e) => setCupom(e.target.value.toUpperCase())} aria-label="Cupom para simular" autoCapitalize="characters" />
        </Field>
        <Field label="Data" hint="Vazio = hoje">
          <Input type="date" value={data} onChange={(e) => setData(e.target.value)} aria-label="Data da simulação" />
        </Field>
      </div>
      {linhas.length === 0 ? (
        <Empty title="Selecione produtos" text="Veja o valor do pedido com as promoções vigentes e o cupom, sem salvar nada." />
      ) : (
        <ul className="lp-lista cel-cartao pr-lista" data-testid="simulador-linhas" aria-label="Valor resultante">
          {linhas.map((l, i) => {
            const x = r?.linhas[i];
            return (
              <LinhaProduto
                key={idsLinhas.chave(i)}
                foto={l.foto_id}
                nome={l.nome}
                secundaria={x?.origem}
                colunas={[
                  { titulo: "Quantidade", valor: <input className="cell num pr-qtd" inputMode="decimal" value={l.quantidade} aria-label={`Quantidade de ${l.nome}`} onChange={(e) => setLinhas(linhas.map((y, j) => (j === i ? { ...y, quantidade: e.target.value } : y)))} /> },
                  { titulo: "Valor", valor: x ? brl(x.valor_unit) : "—" },
                  { titulo: "Promoção", valor: x ? brl(x.desconto_promocao) : "—" },
                  { titulo: "Cupom", valor: x ? brl(x.desconto_cupom) : "—" },
                  { titulo: "Subtotal", valor: x ? brl(x.subtotal) : "—" },
                ]}
              >
                <button type="button" className="icon-btn rm pr-remover" aria-label={`Remover ${l.nome}`} onClick={() => setLinhas(idsLinhas.remover(linhas, i))}>
                  <Trash className="ic" />
                </button>
              </LinhaProduto>
            );
          })}
        </ul>
      )}
      {sim.isError && <p className="err" role="alert">{msgErroLeitura(sim.error, "Não foi possível simular.")}</p>}
      {r && (
        <div className="pr-bloco" aria-live="polite">
          {r.cupom_erro && <p className="err" data-testid="simulador-cupom-erro">{r.cupom_erro}</p>}
          <p className="pr-resumo">
            Valor sem desconto {brl(r.total_cheio)} · promoções − {brl(r.total_promocao)} · cupom − {brl(r.total_cupom)}
          </p>
          <b className="num pr-total" data-testid="simulador-total">Valor final {brl(r.total)}</b>
        </div>
      )}
    </TelaItensCel>
  );
}

export default function PromocoesCelular({ aba, ...props }: Props & { aba: Aba }) {
  return aba === "promocoes" ? <Promocoes {...props} /> : aba === "cupons" ? <Cupons {...props} /> : <ValorResultante {...props} />;
}
