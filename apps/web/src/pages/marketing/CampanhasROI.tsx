import { lazy } from "react";
import { VistaPorModo } from "../../lib/estado-da-tela";
import { brl } from "../../lib/format";
import { Button, Empty, Field, Input, Spinner, Textarea } from "../../ui/ui";
import { AvisoAtualizar, ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { Paginacao } from "../../ui/Paginacao";
import { BuscaSelect } from "../itens/comum";
import { ComMicrofone } from "../../ui/Microfone";
import {
  buscarContasPagarVinculo,
  buscarPromocoesVinculo,
  campanhaROIVazia,
  corpoCampanhaROI,
  TAMANHO_CAMPANHAS_ROI,
  useCampanhaROIEditor,
  useCampanhasROI,
  type CampanhaROIInput,
} from "./campanhas-roi-regras";
import "./marketing.css";

const CampanhasROICelular = lazy(() => import("./celular/CampanhasROICelular"));

export function CampanhasROI() {
  return <VistaPorModo celular={<CampanhasROICelular />} mesa={<CampanhasROIMesa />} />;
}

function CampanhasROIMesa() {
  const st = useCampanhasROI();
  if (!st.podeVer) return <section className="mk-page"><h1>Campanhas</h1><p>Você não tem permissão para acessar campanhas.</p></section>;
  if (st.edicao !== undefined) return <section className="mk-page mk-editor">
    <header className="mk-cabecalho"><h1>{st.edicao ? "Campanha" : "Nova campanha"}</h1>
      <Button type="button" className="btn" onClick={st.fecharEdicao}>Voltar para campanhas</Button>
    </header>
    {st.edicao && st.detalhe.isPending && <Spinner />}
    {st.edicao && estadoDaLista(st.detalhe, false) === "erro" && <ErroCarregar q={st.detalhe} oque="a campanha" />}
    {(!st.edicao || st.detalhe.data) && (
      <EditorCampanha
        key={`${st.edicao}-${st.abertura}`}
        id={st.edicao}
        abertura={st.abertura}
        inicial={st.detalhe.data ? corpoCampanhaROI(st.detalhe.data) : campanhaROIVazia()}
        editavel={st.podeEditar}
        aoSalvar={st.fecharEdicao}
      />
    )}
  </section>;
  return <section className="mk-page">
    <header className="mk-cabecalho"><h1>Campanhas</h1>
      {st.podeEditar && <Button type="button" className="btn primary" onClick={() => st.abrirEdicao("")}>Nova campanha</Button>}
    </header>
    <Field como="div" label="Buscar campanhas"><ComMicrofone aoTexto={st.buscar}><Input type="search" aria-label="Buscar campanhas" value={st.busca} onChange={(e) => st.buscar(e.target.value)} /></ComMicrofone></Field>
    {st.lista.isPending && <Spinner />}
    {estadoDaLista(st.lista, st.lista.data?.total === 0) === "erro" && <ErroCarregar q={st.lista} oque="as campanhas" />}
    <AvisoAtualizar q={st.lista} />
    {st.lista.data?.total === 0 && <Empty title="Nenhuma campanha encontrada." />}
    <ul className="mk-list">
      {st.lista.data?.items?.map((c) => <li key={c.id}><strong>{c.nome}</strong><span>{c.canal}</span>
        <span className="mk-situacao">{c.ativo ? "Ativa" : "Inativa"}</span>
        <Button type="button" className="btn" aria-label={`Abrir campanha ${c.nome}`} onClick={() => st.abrirEdicao(c.id)}>Abrir</Button>
      </li>)}
    </ul>
    <Paginacao pagina={st.pagina} total={st.lista.data?.total ?? 0} tamanho={TAMANHO_CAMPANHAS_ROI} paginar={st.paginar} />
  </section>;
}

function EditorCampanha({ id, abertura, inicial, editavel, aoSalvar }: { id: string; abertura: number; inicial: CampanhaROIInput; editavel: boolean; aoSalvar: () => void }) {
  const ed = useCampanhaROIEditor({ id, abertura, inicial, editavel, aoSalvar });
  return <form onSubmit={(e) => { e.preventDefault(); void ed.salvar(); }}>
    <fieldset className="mk-panel" disabled={!ed.podeAlterar || ed.salvando}>
      <legend>Dados da campanha</legend>
      <div className="mk-fields">
        <Field label="Nome" req error={ed.erros.nome}><Input required maxLength={100} value={ed.campanha.nome} onChange={(e) => ed.mudar("nome", e.target.value)} /></Field>
        <Field label="Canal" req error={ed.erros.canal}><Input required maxLength={80} placeholder="Ex.: Instagram" value={ed.campanha.canal} onChange={(e) => ed.mudar("canal", e.target.value)} /></Field>
        <Field label="Início" req error={ed.erros.inicio}><Input required type="date" value={ed.campanha.inicio} onChange={(e) => ed.mudar("inicio", e.target.value)} /></Field>
        <Field label="Fim" req error={ed.erros.fim}><Input required type="date" min={ed.campanha.inicio} value={ed.campanha.fim} onChange={(e) => ed.mudar("fim", e.target.value)} /></Field>
        <label className="mk-check"><input type="checkbox" checked={ed.campanha.ativo} onChange={(e) => ed.mudar("ativo", e.target.checked)} /> Ativa</label>
      </div>
      <Field label="Observações" error={ed.erros.observacoes}><Textarea rows={3} maxLength={4000} value={ed.campanha.observacoes ?? ""} onChange={(e) => ed.mudar("observacoes", e.target.value)} /></Field>
      {ed.campanha.email_campanha_id ? <div className="mk-actions">
        <span>Promoção por e-mail vinculada</span>
        {ed.podeAlterar && ed.can("marketing.promocoes.ver|marketing.promocoes.editar") && <Button type="button" className="btn" onClick={() => ed.mudar("email_campanha_id", undefined)}>Desvincular promoção</Button>}
      </div> : ed.podeAlterar && ed.can("marketing.promocoes.ver|marketing.promocoes.editar") && <BuscaSelect
        label="Buscar promoção por e-mail" placeholder="Buscar pelo nome"
        buscar={buscarPromocoesVinculo}
        render={(c) => c.nome} onPick={(c) => ed.mudar("email_campanha_id", c.id)}
      />}
      {ed.erros.email_campanha_id && <p role="alert">{ed.erros.email_campanha_id}</p>}
    </fieldset>
    <fieldset className="mk-panel" disabled={!ed.podeAlterar || ed.salvando}>
      <legend>Custos</legend>
      {ed.temInacessivel && <p>Esta campanha tem custos vinculados a uma loja fora do seu acesso.</p>}
      {ed.erros.custos && <p role="alert">{ed.erros.custos}</p>}
      {ed.campanha.custos.map((c, i) => <div className="mk-fields" key={ed.chaves[i]}>
        <Field label="Data do custo" req><Input type="date" required value={c.data} onChange={(e) => ed.mudarCusto(i, { data: e.target.value })} /></Field>
        <Field label="Descrição do custo" req><Input required maxLength={200} value={c.descricao} onChange={(e) => ed.mudarCusto(i, { descricao: e.target.value })} /></Field>
        <Field label="Valor do custo" req={!c.lancamento_id}><Input required={!c.lancamento_id} readOnly={!!c.lancamento_id} inputMode="decimal"
          value={c.valor} onChange={(e) => ed.mudarCusto(i, { valor: e.target.value })} /></Field>
        {c.lancamento_id ? <div className="mk-actions"><span>Lançamento vinculado</span>
          {ed.podeAlterar && ed.can("financeiro.pagar.ver") && <Button type="button" className="btn" onClick={() => ed.mudarCusto(i, { lancamento_id: undefined, valor: "" })}>Desvincular lançamento</Button>}
        </div> : ed.podeAlterar && ed.can("financeiro.pagar.ver") && <BuscaSelect
          label="Buscar conta a pagar" placeholder="Buscar lançamento"
          buscar={buscarContasPagarVinculo}
          render={(l) => `${l.descricao} · ${brl(Number(l.valor))}`}
          onPick={(l) => ed.mudarCusto(i, { lancamento_id: l.id, descricao: l.descricao, valor: l.valor })}
        />}
        {ed.podeAlterar && ed.campanha.custos.length > 1 && <Button type="button" className="btn" aria-label={`Remover custo ${i + 1}`} onClick={() => ed.removerCusto(i)}>Remover</Button>}
      </div>)}
      {ed.podeAlterar && <Button type="button" className="btn" disabled={ed.campanha.custos.length >= 200} onClick={ed.adicionarCusto}>Adicionar custo</Button>}
    </fieldset>
    {ed.erroGeral && <p role="alert">{ed.erroGeral}</p>}
    {ed.podeAlterar && <Button type="submit" className="btn primary" carregando={ed.salvando}>Salvar campanha</Button>}
  </form>;
}
