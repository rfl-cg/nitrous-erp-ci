import { ApiError, type Schemas } from "@nitrous/api-client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { brl } from "../../lib/format";
import { novoId } from "../../lib/id";
import { api, useCan } from "../../lib/session";
import { Button, Empty, Field, Input, Spinner, useToast, Textarea } from "../../ui/ui";
import { AvisoAtualizar, ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { Paginacao } from "../../ui/Paginacao";
import { hoje } from "../vendas/comum";
import { BuscaSelect } from "../itens/comum";
import "./marketing.css";
import { ComMicrofone } from "../../ui/Microfone";

const base = "/marketing/campanhas-roi";
type Campanha = Schemas["CampanhaROIInput"];
type Custo = Schemas["CustoCampanhaROI"];
const novoCusto = (): Custo => ({ data: hoje(), descricao: "", valor: "" });
const inicial = (): Campanha => ({ nome: "", canal: "", inicio: hoje(), fim: hoje(), ativo: true, custos: [novoCusto()] });
const tamanho = 25;

export function CampanhasROI() {
  const can = useCan();
  const [busca, buscar] = useState("");
  const [pagina, paginar] = useState(1);
  const [edicao, editar] = useState<string>();
  const podeEditar = can("marketing.campanhas.editar");
  const podeVer = podeEditar || can("marketing.campanhas.ver");
  const lista = useQuery({
    queryKey: ["campanhas-roi", busca, pagina], enabled: podeVer && edicao === undefined,
    queryFn: () => api.call(api.client.GET(base, { params: { query: { q: busca, page: pagina, per_page: tamanho } } })),
  });
  const detalhe = useQuery({
    queryKey: ["campanha-roi", edicao], enabled: podeVer && !!edicao,
    queryFn: () => api.call(api.client.GET("/marketing/campanhas-roi/{id}", { params: { path: { id: edicao! } } })),
  });
  if (!podeVer) return <section className="mk-page"><h1>Campanhas</h1><p>Você não tem permissão para acessar campanhas.</p></section>;
  if (edicao !== undefined) return <section className="mk-page mk-editor">
    <header className="mk-cabecalho"><h1>{edicao ? "Campanha" : "Nova campanha"}</h1>
      <Button type="button" className="btn" onClick={() => editar(undefined)}>Voltar para campanhas</Button>
    </header>
    {edicao && detalhe.isPending && <Spinner />}
    {edicao && estadoDaLista(detalhe, false) === "erro" && <ErroCarregar q={detalhe} oque="a campanha" />}
    {(!edicao || detalhe.data) && <EditorCampanha key={edicao} id={edicao} inicial={detalhe.data ? corpoCampanha(detalhe.data) : inicial()} editavel={podeEditar} aoSalvar={() => editar(undefined)} />}
  </section>;
  return <section className="mk-page">
    <header className="mk-cabecalho"><h1>Campanhas</h1>
      {podeEditar && <Button type="button" className="btn primary" onClick={() => editar("")}>Nova campanha</Button>}
    </header>
    <Field como="div" label="Buscar campanhas"><ComMicrofone aoTexto={(t) => { buscar(t); paginar(1); }}><Input type="search" aria-label="Buscar campanhas" value={busca} onChange={(e) => { buscar(e.target.value); paginar(1); }} /></ComMicrofone></Field>
    {lista.isPending && <Spinner />}
    {estadoDaLista(lista, lista.data?.total === 0) === "erro" && <ErroCarregar q={lista} oque="as campanhas" />}
    <AvisoAtualizar q={lista} />
    {lista.data?.total === 0 && <Empty title="Nenhuma campanha encontrada." />}
    <ul className="mk-list">
      {lista.data?.items?.map((c) => <li key={c.id}><strong>{c.nome}</strong><span>{c.canal}</span>
        <span className="mk-situacao">{c.ativo ? "Ativa" : "Inativa"}</span>
        <Button type="button" className="btn" aria-label={`Abrir campanha ${c.nome}`} onClick={() => editar(c.id)}>Abrir</Button>
      </li>)}
    </ul>
    <Paginacao pagina={pagina} total={lista.data?.total ?? 0} tamanho={tamanho} paginar={paginar} />
  </section>;
}

function corpoCampanha(detalhe: Schemas["CampanhaROIDetalhe"]): Campanha {
  const { nome, canal, inicio, fim, ativo, observacoes, email_campanha_id, custos, versao } = detalhe;
  return { nome, canal, inicio, fim, ativo, observacoes, email_campanha_id, custos, versao };
}

function EditorCampanha({ id, inicial: dados, editavel, aoSalvar }: { id: string; inicial: Campanha; editavel: boolean; aoSalvar: () => void }) {
  const [campanha, setCampanha] = useState(dados);
  editavel = editavel && !dados.custos.some((c) => c.inacessivel);
  const [erros, setErros] = useState<Record<string, string>>({});
  const [chaves, setChaves] = useState(() => dados.custos.map(() => novoId()));
  const can = useCan();
  const toast = useToast();
  const qc = useQueryClient();
  const mudar = <K extends keyof Campanha>(campo: K, valor: Campanha[K]) => {
    setCampanha((atual) => ({ ...atual, [campo]: valor }));
  };
  const mudarCusto = (i: number, valor: Partial<Custo>) => {
    setCampanha((atual) => ({ ...atual, custos: atual.custos.map((c, j) => j === i ? { ...c, ...valor } : c) }));
  };
  const salvar = useMutation({
    mutationFn: () => api.call(id
      ? api.client.PUT("/marketing/campanhas-roi/{id}", { params: { path: { id } }, body: campanha })
      : api.client.POST(base, { body: campanha })),
    onSuccess: async () => {
      await Promise.all([qc.invalidateQueries({ queryKey: ["campanhas-roi"] }), qc.invalidateQueries({ queryKey: ["campanha-roi", id] }), qc.invalidateQueries({ queryKey: ["relatorio-roi"] })]);
      toast("Campanha salva.");
      aoSalvar();
    },
    onError: (erro) => {
      setErros(erro instanceof ApiError ? erro.fields ?? {} : {});
      toast(erro.message, "erro");
    },
  });
  return <form onSubmit={(e) => { e.preventDefault(); salvar.mutate(); }}>
    <fieldset className="mk-panel" disabled={!editavel || salvar.isPending}>
      <legend>Dados da campanha</legend>
      <div className="mk-fields">
        <Field label="Nome" req error={erros.nome}><Input required maxLength={100} value={campanha.nome} onChange={(e) => mudar("nome", e.target.value)} /></Field>
        <Field label="Canal" req error={erros.canal}><Input required maxLength={80} placeholder="Ex.: Instagram" value={campanha.canal} onChange={(e) => mudar("canal", e.target.value)} /></Field>
        <Field label="Início" req error={erros.inicio}><Input required type="date" value={campanha.inicio} onChange={(e) => mudar("inicio", e.target.value)} /></Field>
        <Field label="Fim" req error={erros.fim}><Input required type="date" min={campanha.inicio} value={campanha.fim} onChange={(e) => mudar("fim", e.target.value)} /></Field>
        <label className="mk-check"><input type="checkbox" checked={campanha.ativo} onChange={(e) => mudar("ativo", e.target.checked)} /> Ativa</label>
      </div>
      <Field label="Observações" error={erros.observacoes}><Textarea rows={3} maxLength={4000} value={campanha.observacoes ?? ""} onChange={(e) => mudar("observacoes", e.target.value)} /></Field>
      {campanha.email_campanha_id ? <div className="mk-actions">
        <span>Promoção por e-mail vinculada</span>
        {editavel && can("marketing.promocoes.ver|marketing.promocoes.editar") && <Button type="button" className="btn" onClick={() => mudar("email_campanha_id", undefined)}>Desvincular promoção</Button>}
      </div> : editavel && can("marketing.promocoes.ver|marketing.promocoes.editar") && <BuscaSelect
        label="Buscar promoção por e-mail" placeholder="Buscar pelo nome"
        buscar={async (q) => (await api.call(api.client.GET("/marketing/campanhas", { params: { query: { q, per_page: 20 } } }))).items ?? []}
        render={(c) => c.nome} onPick={(c) => mudar("email_campanha_id", c.id)}
      />}
      {erros.email_campanha_id && <p role="alert">{erros.email_campanha_id}</p>}
    </fieldset>
    <fieldset className="mk-panel" disabled={!editavel || salvar.isPending}>
      <legend>Custos</legend>
      {dados.custos.some((c) => c.inacessivel) && <p>Esta campanha tem custos vinculados a uma loja fora do seu acesso.</p>}
      {erros.custos && <p role="alert">{erros.custos}</p>}
      {campanha.custos.map((c, i) => <div className="mk-fields" key={chaves[i]}>
        <Field label="Data do custo" req><Input type="date" required value={c.data} onChange={(e) => mudarCusto(i, { data: e.target.value })} /></Field>
        <Field label="Descrição do custo" req><Input required maxLength={200} value={c.descricao} onChange={(e) => mudarCusto(i, { descricao: e.target.value })} /></Field>
        <Field label="Valor do custo" req={!c.lancamento_id}><Input required={!c.lancamento_id} readOnly={!!c.lancamento_id} inputMode="decimal"
          value={c.valor} onChange={(e) => mudarCusto(i, { valor: e.target.value })} /></Field>
        {c.lancamento_id ? <div className="mk-actions"><span>Lançamento vinculado</span>
          {editavel && can("financeiro.pagar.ver") && <Button type="button" className="btn" onClick={() => mudarCusto(i, { lancamento_id: undefined, valor: "" })}>Desvincular lançamento</Button>}
        </div> : editavel && can("financeiro.pagar.ver") && <BuscaSelect
          label="Buscar conta a pagar" placeholder="Buscar lançamento"
          buscar={async (q) => (await api.call(api.client.GET("/financeiro/contas-a-pagar", { params: { query: { descricao: q, per_page: 20 } } }))).items ?? []}
          render={(l) => `${l.descricao} · ${brl(Number(l.valor))}`}
          onPick={(l) => mudarCusto(i, { lancamento_id: l.id, descricao: l.descricao, valor: l.valor })}
        />}
        {editavel && campanha.custos.length > 1 && <Button type="button" className="btn" aria-label={`Remover custo ${i + 1}`} onClick={() => {
          mudar("custos", campanha.custos.filter((_, j) => j !== i));
          setChaves(chaves.filter((_, j) => j !== i));
        }}>Remover</Button>}
      </div>)}
      {editavel && <Button type="button" className="btn" disabled={campanha.custos.length >= 200} onClick={() => {
        mudar("custos", [...campanha.custos, novoCusto()]);
        setChaves([...chaves, novoId()]);
      }}>Adicionar custo</Button>}
    </fieldset>
    {salvar.isError && <p role="alert">{salvar.error.message}</p>}
    {editavel && <Button type="submit" className="btn primary" carregando={salvar.isPending}>Salvar campanha</Button>}
  </form>;
}
