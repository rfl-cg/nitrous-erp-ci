// Nova cotação e edição de cotação no celular (CEL-10, moldes `Passos` e `FormularioPartes`).
// Consome o mesmo hook `useCotacaoForm` da tela do computador, sem copiar lógica.
import { ArrowsClockwise, EnvelopeSimple, Trash } from "@phosphor-icons/react";
import { useNavigate } from "@tanstack/react-router";
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { contagem } from "../../../lib/format";
import { buscarFornecedores } from "../../../lib/listas-apoio";
import { useCan } from "../../../lib/session";
import { Anexos } from "../../../ui/Anexos";
import { FormularioPartes } from "../../../ui/celular/FormularioPartes";
import { Passos } from "../../../ui/celular/Passos";
import { Secao } from "../../../ui/celular/Secao";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { EmailInput } from "../../../ui/EmailInput";
import { ErroCarregar, erroDoDetalhe } from "../../../ui/ErroCarregar";
import { LinhaProduto } from "../../../ui/LinhaProduto";
import { useSaidaSegura } from "../../../lib/saida-segura";
import { Button, Field, Input, Spinner } from "../../../ui/ui";
import { BuscaSelect } from "../../itens/comum";
import { BuscaItem, CamposExtrasInputs } from "../comum";
import { useCotacaoForm } from "../cotacoesRegras";
import "../estoque.css";
import "./compras-celular.css";

export default function CotacaoFormCelular({ id }: { id?: string }) {
  const can = useCan();
  const nav = useNavigate();
  const liberar = useRef<() => void>(() => {});
  const f = useCotacaoForm(id, () => liberar.current());
  const saida = useSaidaSegura(f.tocou);
  liberar.current = saida.liberar;
  const [passo, setPasso] = useState(0);
  const [parte, setParte] = useState("dados");
  const fornsRef = useRef<HTMLDivElement>(null);
  const itensRef = useRef<HTMLDivElement>(null);

  useLayoutEffect(() => {
    window.scrollTo(0, 0);
  }, [id]);

  useEffect(() => {
    const chaves = Object.keys(f.erros);
    if (chaves.length === 0) return;
    if (chaves.some((k) => k === "data" || k === "prazo" || k.startsWith("campos_extras."))) {
      setParte("dados");
      setPasso(0);
    } else if (chaves.some((k) => k === "fornecedores" || k.startsWith("fornecedores."))) {
      setParte("forns");
      setPasso(1);
    } else if (chaves.some((k) => k === "itens" || k.startsWith("itens."))) {
      setParte("itens");
      setPasso(2);
    }
  }, [f.erros]);

  const voltarLista = () => void nav({ to: "/estoque/cotacoes" });

  if (id && erroDoDetalhe(f.existente)) {
    return (
      <div className="cmp-cel">
        <Tela nome="cotacao-erro" topo={<Topo titulo="Cotação" aoVoltar={voltarLista} />}>
          <ErroCarregar q={f.existente} oque="a cotação" />
        </Tela>
      </div>
    );
  }
  if (id && !f.versao) return <Spinner />;

  const errosDados = Boolean(f.erros.data || f.erros.prazo || Object.keys(f.erros).some((k) => k.startsWith("campos_extras.")));
  const errosForns = Boolean(f.erros.fornecedores || Object.keys(f.erros).some((k) => k.startsWith("fornecedores.")));
  const errosItens = Boolean(f.erros.itens || Object.keys(f.erros).some((k) => k.startsWith("itens.")));

  const blocoDados = (
    <div className="cmp-form-bloco" onInput={() => f.setTocou(true)}>
      <div className="cel-cartao cmp-cartao">
        <div className="cmp-par">
          <Field label="Data" req error={f.erros.data}>
            <Input type="date" value={f.data} onChange={(e) => f.setData(e.target.value)} aria-label="Data" />
          </Field>
          <Field label="Prazo de recebimento" hint="O fornecedor vê este prazo" error={f.erros.prazo}>
            <Input type="date" value={f.prazo} onChange={(e) => f.setPrazo(e.target.value)} aria-label="Prazo de recebimento" />
          </Field>
        </div>
        <CamposExtrasInputs entidade="cotacao" valores={f.extras} onChange={f.setExtras} erros={f.erros} />
      </div>
    </div>
  );

  const blocoForns = (
    <div className="cmp-form-bloco" ref={fornsRef} onInput={() => f.setTocou(true)}>
      {f.forns.length > 0 && (
        <div className="cel-cartao">
          {f.forns.map((forn, i) => (
            <div className="cmp-item-ed" key={forn.fornecedor_id}>
              <div className="cmp-item-topo">
                <strong>{forn.nome}</strong>
                <button
                  type="button"
                  className="icon-btn rm"
                  onClick={() => {
                    f.setTocou(true);
                    f.setForns(f.forns.filter((_, j) => j !== i));
                  }}
                  aria-label={`Remover ${forn.nome}`}
                >
                  <Trash className="ic" />
                </button>
              </div>
              <label className="cmp-campo-linha">
                <span>E-mail *</span>
                <EmailInput
                  value={forn.email}
                  onChange={(e) => f.setForns(f.forns.map((x, j) => (j === i ? { ...x, email: e.target.value } : x)))}
                  placeholder="E-mail *"
                  aria-label={`E-mail de ${forn.nome}`}
                  className={f.erros[`fornecedores.${i}.email`] ? "invalid" : ""}
                />
              </label>
              <label className="cmp-campo-linha">
                <span>Celular</span>
                <Input
                  kind="telefone"
                  type="tel"
                  value={forn.celular}
                  onChange={(e) => f.setForns(f.forns.map((x, j) => (j === i ? { ...x, celular: e.target.value } : x)))}
                  placeholder="Celular"
                  aria-label={`Celular de ${forn.nome}`}
                />
              </label>
              <button
                type="button"
                className="btn"
                disabled={f.carregandoDe !== null}
                aria-busy={f.carregandoDe === forn.fornecedor_id}
                onClick={() => void f.carregarItens(forn)}
              >
                <ArrowsClockwise className="ic" />
                Carregar itens
              </button>
            </div>
          ))}
        </div>
      )}
      <div className="cel-cartao cmp-cartao">
        <BuscaSelect
          label="Adicionar fornecedor"
          placeholder="Adicionar fornecedor"
          buscar={buscarFornecedores}
          render={(p) => (
            <>
              {p.nome}
              <small>{p.email || "sem e-mail"}</small>
            </>
          )}
          onPick={f.addForn}
        />
        {f.erros.fornecedores && <p className="cmp-erro" role="alert">{f.erros.fornecedores}</p>}
      </div>
    </div>
  );

  const blocoItens = (
    <div className="cmp-form-bloco" ref={itensRef} onInput={() => f.setTocou(true)}>
      {f.itens.length > 0 && (
        <div className="cel-cartao">
          {f.itens.map((it, i) => (
            <div className="cmp-item-ed" key={it.item_id}>
              <div className="cmp-item-topo">
                {/* Foto sem ação de toque: CEL-09A plugará o visualizador compartilhado na junção do lote */}
                <LinhaProduto como="div" foto={it.foto_id} nome={it.nome} />
                <button
                  type="button"
                  className="icon-btn rm"
                  onClick={() => {
                    f.setTocou(true);
                    f.setItens(f.itens.filter((_, j) => j !== i));
                  }}
                  aria-label={`Remover ${it.nome}`}
                >
                  <Trash className="ic" />
                </button>
              </div>
              <div className="cmp-par">
                <label className="cmp-campo-linha">
                  <span>Quantidade</span>
                  <input
                    className={`num ${f.erros[`itens.${i}.quantidade`] ? "invalid" : ""}`}
                    inputMode="decimal"
                    value={it.quantidade}
                    onChange={(e) => f.setItens(f.itens.map((x, j) => (j === i ? { ...x, quantidade: e.target.value } : x)))}
                    aria-label={`Quantidade de ${it.nome}`}
                  />
                </label>
                <label className="cmp-campo-linha">
                  <span>Unidade</span>
                  <input
                    value={it.unidade}
                    onChange={(e) => f.setItens(f.itens.map((x, j) => (j === i ? { ...x, unidade: e.target.value } : x)))}
                    aria-label={`Unidade de ${it.nome}`}
                  />
                </label>
              </div>
              <label className="cmp-campo-linha">
                <span>Detalhes</span>
                <input
                  value={it.detalhes}
                  onChange={(e) => f.setItens(f.itens.map((x, j) => (j === i ? { ...x, detalhes: e.target.value } : x)))}
                  placeholder="Opcional"
                  aria-label={`Detalhes de ${it.nome}`}
                />
              </label>
            </div>
          ))}
        </div>
      )}
      <div className="cel-cartao cmp-cartao">
        <BuscaItem
          placeholder="Buscar produto ou serviço"
          onPick={(s) => {
            if (f.itens.some((i) => i.item_id === s.id)) return;
            f.setTocou(true);
            f.setItens([...f.itens, { item_id: s.id, foto_id: s.foto_id, nome: s.nome, codigo: s.codigo, detalhes: "", quantidade: "", unidade: s.unidade_sigla }]);
          }}
        />
        {f.erros.itens && <p className="cmp-erro" role="alert">{f.erros.itens}</p>}
      </div>
    </div>
  );

  const blocoObs = (
    <div className="cmp-form-bloco" onInput={() => f.setTocou(true)}>
      <div className="cel-cartao cmp-cartao">
        <dl className="cmp-totais">
          <div><dt>Fornecedores</dt><dd>{f.forns.length}</dd></div>
          <div><dt>Itens</dt><dd>{f.itens.length}</dd></div>
        </dl>
      </div>
      <div className="cel-cartao cmp-cartao">
        <Field label="Para o fornecedor" hint="Aparece na página em que o fornecedor responde">
          <textarea rows={3} value={f.obsF} onChange={(e) => f.setObsF(e.target.value)} />
        </Field>
        <Field label="Internas" hint="O fornecedor não vê">
          <textarea rows={3} value={f.obsI} onChange={(e) => f.setObsI(e.target.value)} />
        </Field>
      </div>
      <Secao titulo="Anexos">
        <div className="cel-cartao cmp-cartao" data-testid="cotacao-anexos">
          <p className="cmp-mudo">Uso interno: o fornecedor não vê, e eles acompanham a compra gerada. Até 10 arquivos.</p>
          {id ? <Anexos entidade="cotacao" id={id} podeEditar={can("estoque.cotacoes.editar")} /> : <p className="cmp-mudo">Salve o rascunho para anexar arquivos.</p>}
        </div>
      </Secao>
      <Button type="button" className="cel-bt alto largo" carregando={f.salvando} onClick={() => void f.salvar(false)} data-testid="salvar-cotacao">
        Salvar rascunho
      </Button>
    </div>
  );

  if (id) {
    return (
      <div className="cmp-cel" data-testid="cotacao-form-celular">
        {saida.node}
        <FormularioPartes
          nome={`cotacao-editar:${id}`}
          titulo={`Editar cotação nº\u00a0${f.existente.data?.numero ?? ""}`}
          aoVoltar={voltarLista}
          atual={parte}
          aoMudar={setParte}
          aoSalvar={() => f.salvar(true)}
          rotuloSalvar="Salvar e enviar"
          testidSalvar="enviar-cotacao"
          salvando={f.salvando}
          rotuloSalvando="Enviando…"
          partes={[
            { id: "dados", titulo: "Dados", conteudo: blocoDados, comErro: errosDados },
            { id: "forns", titulo: `Fornecedores (${f.forns.length})`, conteudo: blocoForns, comErro: errosForns },
            { id: "itens", titulo: `Itens (${f.itens.length})`, conteudo: blocoItens, comErro: errosItens },
            { id: "obs", titulo: "Envio", conteudo: blocoObs },
          ]}
        />
      </div>
    );
  }

  return (
    <div className="cmp-cel" data-testid="cotacao-form-celular">
      {saida.node}
      <Passos
        nome="cotacao-nova"
        titulo="Nova cotação"
        atual={passo}
        aoMudar={setPasso}
        aoVoltar={voltarLista}
        aoConcluir={() => f.salvar(true)}
        rotuloConcluir="Salvar e enviar"
        testidConcluir="enviar-cotacao"
        salvando={f.salvando}
        rotuloSalvando="Enviando…"
        resumo={{ rotulo: contagem(f.forns.length, "fornecedor", "fornecedores"), valor: contagem(f.itens.length, "item", "itens") }}
        passos={[
          { id: "dados", titulo: "Dados", conteudo: blocoDados },
          {
            id: "forns",
            titulo: "Fornecedores",
            conteudo: blocoForns,
            falta: f.forns.length === 0 ? { texto: "Adicione um fornecedor", ir: () => fornsRef.current?.scrollIntoView({ block: "center" }) } : null,
          },
          {
            id: "itens",
            titulo: "Itens",
            conteudo: blocoItens,
            falta: f.itens.length === 0 ? { texto: "Adicione um item", ir: () => itensRef.current?.scrollIntoView({ block: "center" }) } : null,
          },
          { id: "envio", titulo: "Revisão e envio", conteudo: blocoObs },
        ]}
      />
      <span hidden><EnvelopeSimple aria-hidden="true" /></span>
    </div>
  );
}
