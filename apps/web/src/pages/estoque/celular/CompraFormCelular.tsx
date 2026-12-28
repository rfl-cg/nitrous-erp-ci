// Nova compra, edição e conferência de importação de XML no celular (CEL-10, desenho `xml` + moldes `Passos` e `FormularioPartes`).
// Consome o mesmo hook `useCompraForm` da tela do computador: nenhuma regra de negócio ou cálculo é copiado.
import { CaretDown, PencilSimple, Plus, SlidersHorizontal, Trash } from "@phosphor-icons/react";
import { useNavigate } from "@tanstack/react-router";
import { lazy, Suspense, useEffect, useLayoutEffect, useRef, useState } from "react";
import { brl, contagem } from "../../../lib/format";
import { ativosOuAtual, buscarFornecedores, buscarTransportadoras } from "../../../lib/listas-apoio";
import { OQUE } from "../../../lib/nomes-apoio";
import { n2, qtd } from "../../../lib/numeros";
import { PedirAlteracao } from "../../../ui/AprovacaoCaixa";
import { CampoEscolhido } from "../../../ui/CampoEscolhido";
import { RodapeTarefa } from "../../../ui/celular/Barra";
import { Folha } from "../../../ui/celular/Folha";
import { FormularioPartes } from "../../../ui/celular/FormularioPartes";
import { Passos } from "../../../ui/celular/Passos";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { Secao } from "../../../ui/celular/Secao";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { ErroApoio, ErroCarregar, ErroOpcoes, erroDoDetalhe, opcoesFalharam } from "../../../ui/ErroCarregar";
import { comUnidade, juntar, LinhaProduto } from "../../../ui/LinhaProduto";
import { OCULTO } from "../../../ui/Protegido";
import { useSaidaSegura } from "../../../lib/saida-segura";
import { SeloAssinaturaXML } from "../../../ui/SeloAssinaturaXML";
import { Button, Field, Input, Select, Spinner } from "../../../ui/ui";
import { descontoTexto, ErroCondicoes } from "../../financeiro/condicoes";
import { BuscaSelect, unitario } from "../../itens/comum";
import {
  ConferenciaNotaFaixa,
  FORMAS_COMPRA,
  LANCAMENTO_TEXTO,
  sub,
  trocarUnidade,
  UnidadeDaCompra,
  useCompraForm,
  type Linha,
  type RotaCompra,
} from "../comprasRegras";
import { arquivoXMLLido } from "../compraXML";
import { BuscaItem, CamposExtrasInputs, dataBRd } from "../comum";
import { CamposLote, loteVazio } from "../loteComum";
import "../estoque.css";
import "./compras-celular.css";

const PessoaForm = lazy(() => import("../../cadastros/PessoaForm").then((m) => ({ default: m.PessoaForm })));
const MarcasDaLinha = lazy(() => import("../MarcasDaLinha").then((m) => ({ default: m.MarcasDaLinha })));

export default function CompraFormCelular({ rota, id }: { rota: RotaCompra; id?: string }) {
  const nav = useNavigate();
  const liberar = useRef<() => void>(() => {});
  const f = useCompraForm({ rota, id, aoLiberarSaida: () => liberar.current() });
  const saida = useSaidaSegura(f.tocou);
  liberar.current = saida.liberar;
  const [passo, setPasso] = useState(0);
  const [parte, setParte] = useState(id ? "itens" : "dados");
  const [editarCompleto, setEditarCompleto] = useState(false);
  const [vincularIdx, setVincularIdx] = useState<number | null>(null);
  const [editItemIdx, setEditItemIdx] = useState<number | null>(null);
  const [pagFolha, setPagFolha] = useState(false);
  const fornRef = useRef<HTMLDivElement>(null);
  const itensRef = useRef<HTMLDivElement>(null);

  useLayoutEffect(() => {
    window.scrollTo(0, 0);
  }, [id]);

  // Erro de campo vindo do servidor: abre a aba ou etapa que contém o primeiro campo recusado
  useEffect(() => {
    const chaves = Object.keys(f.erros);
    if (chaves.length === 0) return;
    const emDados = chaves.some((k) => k === "fornecedor_id" || k === "data_emissao" || k === "situacao_id" || k === "numero" || k === "nfe_numero" || k.startsWith("campos_extras."));
    const emItens = chaves.some((k) => k === "itens" || k.startsWith("itens."));
    const emPag = chaves.some((k) => k === "parcelas" || k === "condicao_pagamento_id" || k === "frete" || k === "impostos" || k === "desconto");
    if (emDados) {
      setParte("dados");
      setPasso(0);
    } else if (emItens) {
      setParte("itens");
      setPasso(1);
    } else if (emPag) {
      setParte("pagamento");
      setPasso(2);
    }
  }, [f.erros]);

  const voltarLista = () => void nav({ to: `/estoque/${rota}` });

  if (id && erroDoDetalhe(f.existente)) {
    return (
      <div className="cmp-cel">
        <Tela nome="compra-erro" topo={<Topo titulo="Compra" aoVoltar={voltarLista} />}>
          <ErroCarregar q={f.existente} oque="a compra" />
        </Tela>
      </div>
    );
  }
  if (id && !f.versao) return <Spinner />;
  if (f.cadastrandoForn) {
    return (
      <Suspense fallback={<Spinner />}>
        {saida.node}
        <PessoaForm
          rota="fornecedores"
          embutido={{
            aoSalvar: (p) => {
              f.alterar(f.setForn)({ id: p.id, nome: p.nome });
              f.setCadastrandoForn(false);
            },
            aoFechar: () => f.setCadastrandoForn(false),
          }}
        />
      </Suspense>
    );
  }

  const semValor = f.custoOculto ? { disabled: true, placeholder: "—", title: OCULTO } : {};
  const avisoCustoNaoAtualiza = f.config.data?.custo_compra === "nao_atualizar" && f.cfg.tipo === "produto";
  const errosDados = Boolean(f.erros.fornecedor_id || f.erros.data_emissao || f.erros.situacao_id || f.erros.numero || f.erros.nfe_numero || Object.keys(f.erros).some((k) => k.startsWith("campos_extras.")));
  const errosItens = Boolean(f.erros.itens || Object.keys(f.erros).some((k) => k.startsWith("itens.")));
  const errosPag = Boolean(f.erros.parcelas || f.erros.condicao_pagamento_id || f.erros.frete || f.erros.impostos || f.erros.desconto || f.condErro);

  const blocoDados = (
    <div className="cmp-form-bloco" ref={fornRef}>
      <ErroApoio consultas={[[f.situacoes, OQUE.situacoes], [f.centros, OQUE.centros], [f.configGerais, OQUE.casas]]} />
      {id && f.recusa && <PedirAlteracao tipo="compra" alvoId={id} recusa={f.recusa} />}
      <SeloAssinaturaXML verificacao={f.xmlImportado?.nfe_chave === f.chave ? f.xmlImportado.verificacao_xml : f.existente.data?.nfe_chave === f.chave ? f.existente.data.verificacao_xml : undefined} motivo />
      {f.conferencia && <ConferenciaNotaFaixa c={f.conferencia} onTrocar={arquivoXMLLido() && !id ? f.trocarPedidoConferencia : undefined} />}
      {id && f.existente.data?.conferencia && <ConferenciaNotaFaixa c={f.existente.data.conferencia} />}
      {f.fornXML && (
        <div className="note warn">
          <div style={{ flex: 1, minWidth: 0 }}>
            <b>Fornecedor da nota não cadastrado:</b> {f.fornXML.nome} ({f.fornXML.documento})
            <div style={{ marginTop: 8 }}>
              <button type="button" className="btn" onClick={() => void f.cadastrarFornXML()}>
                Cadastrar fornecedor
              </button>
            </div>
          </div>
        </div>
      )}
      {f.forn && <ErroOpcoes q={f.fornCompra} oque="a situação do fornecedor para compras" />}
      {f.forn && f.compraSit !== "liberado" && (
        <div className="note warn" role="alert" data-testid="aviso-fornecedor-compra">
          <div style={{ flex: 1, minWidth: 0 }}>
            <b>Fornecedor {f.compraSit === "bloqueado" ? "bloqueado" : "em espera"} para compras:</b> {f.fornCompra.data?.compra_motivo || "sem motivo informado"}
            {f.fornCompra.data?.compra_libera_em ? ` (até ${dataBRd(f.fornCompra.data.compra_libera_em)})` : ""}.{" "}
            {f.compraSit === "bloqueado" ? "A compra não será salva: libere o fornecedor no cadastro." : "É possível salvar após a confirmação."}
            {f.compraSit === "em_espera" && (
              <label className="cmp-check" style={{ marginTop: 8 }}>
                <input type="checkbox" checked={f.confirmaEspera} onChange={(e) => f.setConfirmaEspera(e.target.checked)} data-testid="confirmar-espera" />
                Comprar mesmo assim
              </label>
            )}
          </div>
        </div>
      )}
      {avisoCustoNaoAtualiza && (
        <p className="cmp-mudo" role="note">
          O custo dos produtos não é atualizado por esta compra: a configuração «Valor de custo nas compras» está em «Não atualizar» (Compras › Configurações de compras).
        </p>
      )}
      <section className="cel-cartao cmp-cartao">
        <Field como="div" label="Fornecedor" req error={f.erros.fornecedor_id}>
          {f.forn ? (
            <CampoEscolhido nome={f.forn.nome} campo="Fornecedor" rotulo="Alterar fornecedor" onLimpar={() => f.alterar(f.setForn)(null)} />
          ) : (
            <BuscaSelect
              label="Fornecedor"
              placeholder="Digite para buscar"
              buscar={buscarFornecedores}
              render={(p) => (
                <>
                  {p.nome}
                  <small>{p.documento_formatado}</small>
                </>
              )}
              onPick={f.escolherFornecedor}
            />
          )}
          {!f.forn && f.cfg.tipo === "servico" && f.can("cadastros.fornecedores.criar") && (
            <button type="button" className="btn ghost" style={{ marginTop: 8 }} onClick={() => f.setCadastrandoForn(true)} data-testid="novo-fornecedor">
              <Plus className="ic" />
              Novo fornecedor
            </button>
          )}
        </Field>
        <div className="cmp-par">
          <Field label="Data de emissão" req error={f.erros.data_emissao}>
            <Input type="date" value={f.emissao} onChange={(e) => f.alterar(f.setEmissao)(e.target.value)} aria-label="Data de emissão" />
          </Field>
          <Field como="div" label="Número" error={f.erros.numero} hint={f.editNum || id ? undefined : "Automático"}>
            <div className="inbtn">
              <Input className="num" value={f.editNum || id ? f.numero : f.previaNum} disabled={!f.editNum} onChange={(e) => f.alterar(f.setNumero)(e.target.value)} aria-label="Número" />
              <button
                className="btn"
                type="button"
                aria-label="Editar número"
                onClick={() => {
                  f.setEditNum(true);
                  if (!f.numero && f.previaNum) f.alterar(f.setNumero)(f.previaNum);
                }}
              >
                <PencilSimple className="ic" />
              </button>
            </div>
          </Field>
        </div>
        <Field label="Situação" req error={f.erros.situacao_id}>
          <Select value={f.situacao} onChange={(e) => f.alterar(f.setSituacao)(e.target.value)} options={(f.situacoes.data ?? []).map((s) => ({ value: s.id, label: s.nome }))} aria-label="Situação" />
          {f.sitAtual && (
            <small className="lanca" data-testid="lanca">
              Ao salvar: <b>{LANCAMENTO_TEXTO[f.sitAtual.lancamento] ?? f.sitAtual.lancamento}</b>
            </small>
          )}
        </Field>
        <div className="cmp-par">
          <Field label="Número da NF-e" error={f.erros.nfe_numero}>
            <Input value={f.nfe} onChange={(e) => f.alterar(f.setNfe)(e.target.value)} placeholder="Opcional" aria-label="Número da NF-e" />
          </Field>
          <Field label="Centro de custo">
            <Select value={f.cc} onChange={(e) => f.alterar(f.setCc)(e.target.value)} placeholder="Nenhum" options={ativosOuAtual(f.centros.data, f.cc).map((c) => ({ value: c.id, label: c.nome }))} aria-label="Centro de custo" />
          </Field>
        </div>
        <CamposExtrasInputs entidade="compra" valores={f.extras} onChange={f.alterar(f.setExtras)} erros={f.erros} />
      </section>
    </div>
  );

  const editorLinha = (l: Linha, i: number, tipo: "produto" | "servico") => (
    <div key={`${l.item_id}-${f.idsLinhas.chave(i)}`} className="cmp-item-ed">
      <div className="cmp-item-topo">
        {/* Foto sem ação de toque: CEL-09A plugará o visualizador compartilhado na junção do lote */}
        <LinhaProduto
          como="div"
          foto={l.foto_id}
          nome={l.nome}
          secundaria={juntar(l.codigo, l.unidade)}
          colunas={f.custoOculto ? [] : [{ titulo: "Subtotal", valor: brl(sub(l)) }]}
        />
        <div className="cmp-item-acoes">
          {f.temMenu(l, tipo) && (
            <Suspense fallback={null}>
              <MarcasDaLinha
                linha={l}
                aoTrocar={(nova) => f.alterar(f.setLinhas)((ls) => ls.map((x, j) => (j === i && x.item_id === l.item_id ? nova : x)))}
              />
            </Suspense>
          )}
          <button type="button" className="icon-btn rm" onClick={() => f.alterar(f.setLinhas)(f.idsLinhas.remover(f.linhas, i))} aria-label={`Remover ${l.nome}`}>
            <Trash className="ic" />
          </button>
        </div>
      </div>
      {l.uso_consumo && <small data-testid="linha-uso-consumo">Uso e consumo · sem estoque, só financeiro</small>}
      {l.ativo_imobilizado && <small data-testid="linha-ativo">Ativo imobilizado · sem estoque, só financeiro</small>}
      <div className="cmp-par">
        <label className="cmp-campo-linha">
          <span>Quantidade</span>
          <input
            className={`num ${f.erros[`itens.${i}.quantidade`] ? "invalid" : ""}`}
            inputMode={f.gerais?.casas_quantidades === 0 ? "numeric" : "decimal"}
            value={l.quantidade}
            onChange={(e) => f.setCampoLinha(i, "quantidade", e.target.value)}
            aria-label={`Quantidade de ${l.nome}`}
          />
          {f.erros[`itens.${i}.quantidade`] && <small className="err">{f.erros[`itens.${i}.quantidade`]}</small>}
        </label>
        <label className="cmp-campo-linha">
          <span>Valor de custo</span>
          <input
            className="num"
            inputMode="decimal"
            value={l.custo_unit}
            {...semValor}
            onChange={(e) => f.setCampoLinha(i, "custo_unit", e.target.value)}
            onBlur={(e) => e.target.value && f.setCampoLinha(i, "custo_unit", unitario(e.target.value, f.casasValores))}
            aria-label={`Valor de custo de ${l.nome}`}
          />
        </label>
      </div>
      <div className="cmp-par">
        <label className="cmp-campo-linha">
          <span>Desconto</span>
          <input
            className="num"
            inputMode="decimal"
            value={l.desconto}
            {...semValor}
            placeholder="R$"
            onChange={(e) => f.setCampoLinha(i, "desconto", e.target.value)}
            aria-label={`Desconto de ${l.nome}`}
          />
        </label>
        <label className="cmp-campo-linha">
          <span>Detalhes</span>
          <input value={l.detalhes} onChange={(e) => f.setCampoLinha(i, "detalhes", e.target.value)} placeholder="Opcional" aria-label={`Detalhes de ${l.nome}`} />
        </label>
      </div>
      {tipo === "produto" && (
        <UnidadeDaCompra
          l={l}
          aoEscolher={(e) => f.alterar(f.setLinhas)((ls) => ls.map((x, j) => (j === i ? trocarUnidade(x, e) : x)))}
          aoMarcar={(v, fatorCad) => f.alterar(f.setLinhas)((ls) => ls.map((x, j) => (j === i ? { ...x, embalagem: v, fatorCad } : x)))}
          erro={f.erros[`itens.${i}.embalagem_id`] ?? f.erros[`itens.${i}.em_embalagem`]}
        />
      )}
      {l.controla_lote && (
        <CamposLote
          nome={l.nome}
          valor={l.lote ?? loteVazio()}
          onChange={(v) => f.alterar(f.setLinhas)((ls) => ls.map((x, j) => (j === i ? { ...x, lote: v } : x)))}
          obrigatorioValidade={l.validade_obrigatoria !== false}
          erros={{ lote: f.erros[`itens.${i}.lote`], validade: f.erros[`itens.${i}.validade`], fabricacao: f.erros[`itens.${i}.fabricacao`] }}
        />
      )}
    </div>
  );

  const blocoProd = (
    <Secao key="p" titulo={`Produtos (${f.prod.length})`}>
      {f.custoOculto && (
        <p className="cmp-mudo" role="note" data-testid="custo-oculto">
          Os valores de compra estão ocultos para você. Ao salvar, os valores registrados são mantidos; item novo é incluído com o custo do cadastro ou da nota importada.
        </p>
      )}
      {f.prod.length > 0 && <div className="cel-cartao">{f.prod.map(({ l, i }) => editorLinha(l, i, "produto"))}</div>}
      <div className="cel-cartao cmp-cartao">
        <BuscaItem tipo="produto" uso="compra" onPick={f.adicionar} />
        {f.cfg.tipo === "produto" && (
          <button type="button" className="btn ghost" onClick={() => void f.carregarDoFornecedor()}>
            Carregar itens do fornecedor
          </button>
        )}
      </div>
    </Secao>
  );

  const blocoServ = (
    <Secao key="s" titulo={`Serviços (${f.serv.length})`}>
      {f.serv.length > 0 && <div className="cel-cartao">{f.serv.map(({ l, i }) => editorLinha(l, i, "servico"))}</div>}
      <div className="cel-cartao cmp-cartao">
        <BuscaItem tipo="servico" uso="compra" placeholder="Buscar serviço" onPick={f.adicionar} />
      </div>
    </Secao>
  );

  const blocoItens = (
    <div className="cmp-form-bloco" ref={itensRef}>
      {id && f.recusa && <PedirAlteracao tipo="compra" alvoId={id} recusa={f.recusa} />}
      {id && f.forn && f.compraSit !== "liberado" && (
        <div className="note warn" role="alert" data-testid="aviso-fornecedor-compra">
          <div style={{ flex: 1, minWidth: 0 }}>
            <b>Fornecedor {f.compraSit === "bloqueado" ? "bloqueado" : "em espera"} para compras:</b> {f.fornCompra.data?.compra_motivo || "sem motivo informado"}
            {f.fornCompra.data?.compra_libera_em ? ` (até ${dataBRd(f.fornCompra.data.compra_libera_em)})` : ""}.{" "}
            {f.compraSit === "bloqueado" ? "A compra não será salva: libere o fornecedor no cadastro." : "É possível salvar após a confirmação."}
            {f.compraSit === "em_espera" && (
              <label className="cmp-check" style={{ marginTop: 8 }}>
                <input type="checkbox" checked={f.confirmaEspera} onChange={(e) => f.setConfirmaEspera(e.target.checked)} data-testid="confirmar-espera" />
                Comprar mesmo assim
              </label>
            )}
          </div>
        </div>
      )}
      {f.cfg.tipo === "produto" ? [blocoProd, blocoServ] : [blocoServ, blocoProd]}
      {f.erros.itens && <p className="cmp-erro" role="alert">{f.erros.itens}</p>}
    </div>
  );

  const blocoPagamento = (
    <div className="cmp-form-bloco">
      <Secao titulo="Pagamento">
        <div className="cel-cartao cmp-cartao">
          {((f.condicoes.data?.length ?? 0) > 0 || opcoesFalharam(f.condicoes)) && (
            <Field
              label="Condição de pagamento"
              error={f.condErro || f.erros.condicao_pagamento_id}
              hint={f.condicaoId ? `${f.condOrigem ? `${f.condOrigem}. ` : ""}As parcelas seguem a condição e podem ser editadas.` : "Sem condição, as parcelas são iguais por intervalo."}
            >
              {f.condicoes.data && (
                <Select
                  value={f.condicaoId}
                  onChange={(e) => {
                    f.condManual.current = true;
                    f.alterado.current = true;
                    f.setTocou(true);
                    void f.aplicarCondicao(e.target.value);
                  }}
                  placeholder="Sem condição (parcelas iguais)"
                  options={f.condicoes.data.filter((c) => c.ativa || c.id === f.condicaoId).map((c) => ({ value: c.id, label: c.nome }))}
                  aria-label="Condição de pagamento"
                  data-testid="condicao-pagamento"
                />
              )}
              <ErroCondicoes />
            </Field>
          )}
          <div className="cmp-grupo">
            <span className="cmp-rotulo" aria-hidden="true">Forma de pagamento</span>
            <Pilulas
              rotulo="Forma de pagamento"
              opcoes={[
                { valor: "avista", rotulo: "À vista" },
                { valor: "parcelado", rotulo: "Parcelado" },
              ]}
              valor={f.pag}
              aoEscolher={(v) => f.alterar(f.setPag)(v as "avista" | "parcelado")}
            />
          </div>
          <div className="cmp-par">
            <Field label={f.pag === "parcelado" ? "1º vencimento" : "Vencimento"}>
              <input
                type="date"
                value={f.venc}
                onChange={(e) => {
                  f.alterar(f.setVenc)(e.target.value);
                  f.alterar(f.setParcelas)(null);
                  f.alterar(f.setCondicaoId)("");
                  f.setDescAvista(null);
                }}
                aria-label="Vencimento"
              />
            </Field>
            <Field label="Forma">
              <Select
                value={f.forma}
                onChange={(e) => {
                  const v = e.target.value;
                  f.alterar(f.setForma)(v);
                  f.alterar(f.setParcelas)(f.condicaoId && f.parcelas ? f.parcelas.map((x) => ({ ...x, forma: v })) : null);
                }}
                options={[...FORMAS_COMPRA]}
                aria-label="Forma"
              />
            </Field>
          </div>
          {f.pag === "parcelado" && (
            <div className="cmp-par">
              <Field label="Parcelas">
                <input
                  className="num"
                  inputMode="numeric"
                  value={f.nParc}
                  onChange={(e) => {
                    f.alterar(f.setNParc)(e.target.value);
                    f.alterar(f.setParcelas)(null);
                    f.alterar(f.setCondicaoId)("");
                  }}
                  aria-label="Parcelas"
                />
              </Field>
              <Field label="Intervalo (dias)">
                <input
                  className="num"
                  inputMode="numeric"
                  value={f.intervalo}
                  onChange={(e) => {
                    f.alterar(f.setIntervalo)(e.target.value);
                    f.alterar(f.setParcelas)(null);
                    f.alterar(f.setCondicaoId)("");
                  }}
                  aria-label="Intervalo"
                />
              </Field>
            </div>
          )}
          {f.pag === "parcelado" && (
            <ul className="cmp-parc-lista" aria-label="Parcelas do pagamento">
              {f.parcelasFinal.map((p, k) => (
                <li key={k} style={{ paddingInline: 0 }}>
                  <div className="cmp-par" style={{ width: "100%" }}>
                    <label className="cmp-campo-linha">
                      <span>Parcela {k + 1} de {f.parcelasFinal.length} · vencimento</span>
                      <input
                        type="date"
                        value={p.vencimento}
                        onChange={(e) => {
                          f.editouParc.current = true;
                          const v = e.target.value;
                          f.alterar(f.setParcelas)(f.parcelasFinal.map((x, j) => (j === k ? { ...x, vencimento: v, ...(x.desconto_ate && x.desconto_ate > v ? { desconto_ate: v } : {}) } : x)));
                        }}
                        aria-label={`Vencimento da parcela ${k + 1}`}
                      />
                    </label>
                    <label className="cmp-campo-linha">
                      <span>Valor</span>
                      <input
                        className="num"
                        inputMode="decimal"
                        value={p.valor}
                        {...semValor}
                        onChange={(e) => {
                          f.editouParc.current = true;
                          f.alterar(f.setParcelas)(f.parcelasFinal.map((x, j) => (j === k ? { ...x, valor: e.target.value } : x)));
                        }}
                        aria-label={`Valor da parcela ${k + 1}`}
                      />
                    </label>
                  </div>
                  {f.temDesc && p.desconto_pct && p.desconto_ate && <small className="cmp-mudo">{descontoTexto(p.desconto_pct, p.desconto_ate)}</small>}
                </li>
              ))}
            </ul>
          )}
          {(f.erros.parcelas || (!f.custoOculto && Math.abs(f.somaParc - f.total) > 0.009)) && (
            <div className="cmp-grupo">
              <p className="cmp-erro" role="alert">
                {f.erros.parcelas ?? `A soma das parcelas (${brl(f.somaParc)}) é diferente do total (${brl(f.total)}).`}
              </p>
              <button
                type="button"
                className="btn ghost"
                onClick={() => {
                  f.alterado.current = true;
                  f.setTocou(true);
                  if (f.condicaoId) void f.aplicarCondicao(f.condicaoId, f.condOrigem);
                  else f.setParcelas(null);
                }}
              >
                Recalcular
              </button>
            </div>
          )}
        </div>
      </Secao>

      <Secao titulo="Transporte">
        <div className="cel-cartao cmp-cartao">
          <Field como="div" label="Transportadora">
            {f.transp ? (
              <CampoEscolhido nome={f.transp.nome} campo="Transportadora" rotulo="Alterar transportadora" onLimpar={() => f.alterar(f.setTransp)(null)} />
            ) : (
              <BuscaSelect label="Transportadora" placeholder="Digite para buscar" buscar={buscarTransportadoras} render={(p) => p.nome} onPick={(p) => f.alterar(f.setTransp)({ id: p.id, nome: p.nome })} />
            )}
          </Field>
          <Field label="Valor do frete" error={f.erros.frete}>
            <div className="money">
              <i>R$</i>
              <Input className="num" inputMode="decimal" value={f.frete} onChange={(e) => f.alterar(f.setFrete)(e.target.value)} onBlur={(e) => e.target.value && f.alterar(f.setFrete)(n2(e.target.value))} aria-label="Valor do frete" {...semValor} />
            </div>
          </Field>
          <label className="cmp-check">
            <input type="checkbox" checked={f.freteSoma} disabled={f.custoOculto} onChange={(e) => f.alterar(f.setFreteSoma)(e.target.checked)} />
            Somar frete ao total
          </label>
        </div>
      </Secao>

      <Secao titulo="Impostos e desconto">
        <div className="cel-cartao cmp-cartao">
          <Field label="Impostos" error={f.erros.impostos}>
            <div className="money">
              <i>R$</i>
              <Input className="num" inputMode="decimal" value={f.impostos} onChange={(e) => f.alterar(f.setImpostos)(e.target.value)} onBlur={(e) => e.target.value && f.alterar(f.setImpostos)(n2(e.target.value))} aria-label="Impostos" {...semValor} />
            </div>
          </Field>
          <label className="cmp-check">
            <input type="checkbox" checked={f.impSoma} disabled={f.custoOculto} onChange={(e) => f.alterar(f.setImpSoma)(e.target.checked)} />
            Somar impostos ao total
          </label>
          <Field como="div" label="Desconto" error={f.erros.desconto}>
            <div style={{ display: "flex", alignItems: "center", gap: 8 }}>
              <Input className="num" inputMode="decimal" value={f.desc} onChange={(e) => f.alterar(f.setDesc)(e.target.value)} aria-label="Desconto" style={{ flex: 1 }} {...semValor} />
              <span className="seg-r">
                <button type="button" aria-pressed={f.descTipo === "valor"} disabled={f.custoOculto} onClick={() => f.alterar(f.setDescTipo)("valor")}>R$</button>
                <button type="button" aria-pressed={f.descTipo === "percentual"} disabled={f.custoOculto} onClick={() => f.alterar(f.setDescTipo)("percentual")}>%</button>
              </span>
            </div>
          </Field>
        </div>
      </Secao>
    </div>
  );

  const blocoObs = (
    <div className="cmp-form-bloco">
      <div className="cel-cartao cmp-cartao">
        <dl className="cmp-totais">
          <div><dt>Fornecedor</dt><dd>{f.forn?.nome ?? "—"}</dd></div>
          <div><dt>Situação</dt><dd>{f.sitAtual?.nome ?? "—"}</dd></div>
          <div><dt>Itens</dt><dd>{f.linhas.length}</dd></div>
          {!f.custoOculto && (
            <div className="cmp-total-linha"><dt>Total</dt><dd data-testid="total-compra">{brl(f.total)}</dd></div>
          )}
        </dl>
      </div>
      <div className="cel-cartao cmp-cartao">
        <Field label="Observações">
          <textarea rows={3} value={f.obs} onChange={(e) => f.alterar(f.setObs)(e.target.value)} placeholder="Sai impressa na compra" />
        </Field>
        <Field label="Observações internas">
          <textarea rows={3} value={f.obsInt} onChange={(e) => f.alterar(f.setObsInt)(e.target.value)} placeholder="Uso interno, não sai na impressão" />
        </Field>
      </div>
    </div>
  );

  // ---------------- MODO XML (desenho `xml.webp`) ----------------
  if (!id && f.veioDoXML && !editarCompleto) {
    const itemVinc = vincularIdx !== null ? f.semVinculo[vincularIdx] : undefined;
    const itemEdit = editItemIdx !== null ? f.linhas[editItemIdx] : undefined;
    const faltaXml = !f.forn
      ? { texto: "Selecione o fornecedor", ir: () => fornRef.current?.scrollIntoView({ block: "center" }) }
      : f.linhas.length === 0
        ? { texto: "Vincule ou adicione um item", ir: () => itensRef.current?.scrollIntoView({ block: "center" }) }
        : null;
    const lancaEstoque = f.sitAtual?.lancamento === "estoque" || f.sitAtual?.lancamento === "estoque_financeiro";
    return (
      <div className="cmp-cel" data-testid="compra-xml-celular">
        {saida.node}
        {f.gerenteNode}
        <Tela
          nome="compra-xml"
          topo={
            <Topo
              titulo={f.nfe ? `Nota nº\u00a0${f.nfe}` : "Importar XML"}
              subtitulo={[f.forn?.nome ?? f.fornXML?.nome, !f.custoOculto && brl(f.total)].filter(Boolean).join(" · ")}
              aoVoltar={voltarLista}
              acoes={[{ rotulo: "Editar todos os campos", icone: SlidersHorizontal, aoTocar: () => setEditarCompleto(true) }]}
            />
          }
          rodape={
            <RodapeTarefa
              resumo={
                f.semVinculo.length > 0
                  ? { rotulo: "Vínculo pendente", valor: contagem(f.semVinculo.length, "produto", "produtos") }
                  : { rotulo: "Total", valor: f.custoOculto ? "—" : brl(f.total) }
              }
              acao={{
                id: "salvar-compra-xml",
                testid: "salvar-compra",
                rotulo: lancaEstoque ? "Registrar entrada" : "Salvar compra",
                aoTocar: () => f.salvar(),
                carregando: f.salvando,
                rotuloCarregando: "Salvando…",
                falta: faltaXml,
              }}
            />
          }
        >
          <ErroApoio consultas={[[f.situacoes, OQUE.situacoes], [f.centros, OQUE.centros], [f.configGerais, OQUE.casas]]} />
          <SeloAssinaturaXML verificacao={f.xmlImportado?.nfe_chave === f.chave ? f.xmlImportado.verificacao_xml : undefined} motivo />
          {f.conferencia && <ConferenciaNotaFaixa c={f.conferencia} onTrocar={arquivoXMLLido() ? f.trocarPedidoConferencia : undefined} />}
          {f.fornXML && (
            <div className="note warn">
              <div style={{ flex: 1, minWidth: 0 }}>
                <b>Fornecedor da nota não cadastrado:</b> {f.fornXML.nome} ({f.fornXML.documento})
                <div style={{ marginTop: 8 }}>
                  <button type="button" className="btn" onClick={() => void f.cadastrarFornXML()}>
                    Cadastrar fornecedor
                  </button>
                </div>
              </div>
            </div>
          )}
          <div className="cel-cartao cmp-cartao" ref={fornRef}>
            <Field como="div" label="Fornecedor" req error={f.erros.fornecedor_id}>
              {f.forn ? (
                <CampoEscolhido nome={f.forn.nome} campo="Fornecedor" rotulo="Alterar fornecedor" onLimpar={() => f.alterar(f.setForn)(null)} />
              ) : (
                <BuscaSelect
                  label="Fornecedor"
                  placeholder="Digite para buscar"
                  buscar={buscarFornecedores}
                  render={(p) => (
                    <>
                      {p.nome}
                      <small>{p.documento_formatado}</small>
                    </>
                  )}
                  onPick={f.escolherFornecedor}
                />
              )}
            </Field>
            {f.forn && f.compraSit !== "liberado" && (
              <div className="note warn" role="alert" data-testid="aviso-fornecedor-compra" style={{ marginBottom: 0 }}>
                <div style={{ flex: 1, minWidth: 0 }}>
                  <b>Fornecedor {f.compraSit === "bloqueado" ? "bloqueado" : "em espera"} para compras:</b> {f.fornCompra.data?.compra_motivo || "sem motivo informado"}
                  {f.compraSit === "em_espera" && (
                    <label className="cmp-check" style={{ marginTop: 8 }}>
                      <input type="checkbox" checked={f.confirmaEspera} onChange={(e) => f.setConfirmaEspera(e.target.checked)} data-testid="confirmar-espera" />
                      Comprar mesmo assim
                    </label>
                  )}
                </div>
              </div>
            )}
          </div>

          {f.semVinculo.length > 0 && (
            <Secao titulo="Produtos sem vínculo">
              <p className="cmp-mudo">
                {contagem(f.semVinculo.length, "item", "itens")} da nota sem produto no cadastro.
              </p>
              <div className="cel-cartao">
                <ul className="lp-lista" aria-label="Produtos sem vínculo">
                  {f.semVinculo.map((x, k) => (
                    <LinhaProduto
                      key={`${x.codigo}-${x.n_item_xml ?? k}`}
                      nome={x.nome}
                      secundaria="Produto não cadastrado"
                      colunas={[
                        { titulo: "Quantidade", valor: comUnidade(qtd(x.quantidade), x.unidade) },
                        !f.custoOculto && { titulo: "Custo", valor: brl(x.custo_unit) },
                      ]}
                      controle={
                        <button type="button" className="cmp-xml-vincular" onClick={() => setVincularIdx(k)} data-testid="xml-vincular">
                          Vincular
                        </button>
                      }
                    />
                  ))}
                </ul>
              </div>
            </Secao>
          )}

          <div ref={itensRef}>
            <Secao titulo={`Produtos vinculados (${f.linhas.length})`}>
              {f.linhas.length > 0 ? (
                <div className="cel-cartao">
                  <ul className="lp-lista" aria-label="Produtos vinculados">
                    {f.linhas.map((l, i) => (
                      <li key={`${l.item_id}-${f.idsLinhas.chave(i)}`}>
                        <button type="button" className="cmp-xml-tocar" onClick={() => setEditItemIdx(i)}>
                          <LinhaProduto
                            como="div"
                            foto={l.foto_id}
                            nome={l.nome}
                            secundaria={juntar(
                              l.detalhes && `Na nota: ${l.detalhes}`,
                              l.emb && `${l.emb.sigla} (com ${qtd(l.emb.fator)})`,
                              l.embalagem && l.fatorCad && `Embalagem com ${qtd(l.fatorCad)}`,
                            )}
                            colunas={[
                              { titulo: "Quantidade", valor: comUnidade(qtd(l.quantidade), l.unidade) },
                              !f.custoOculto && { titulo: "Custo", valor: brl(l.custo_unit) },
                              !f.custoOculto && { titulo: "Total", valor: brl(sub(l)) },
                            ]}
                          >
                            {l.uso_consumo && <small data-testid="linha-uso-consumo" style={{ display: "block", marginTop: 4 }}>Uso e consumo · sem estoque, só financeiro</small>}
                            {l.ativo_imobilizado && <small data-testid="linha-ativo" style={{ display: "block", marginTop: 4 }}>Ativo imobilizado · sem estoque, só financeiro</small>}
                          </LinhaProduto>
                        </button>
                      </li>
                    ))}
                  </ul>
                </div>
              ) : (
                <div className="cel-cartao cmp-cartao">
                  <p className="cmp-mudo">Nenhum item vinculado ainda.</p>
                </div>
              )}
              <div className="cel-cartao cmp-cartao">
                <BuscaItem tipo="produto" uso="compra" onPick={f.adicionar} />
              </div>
            </Secao>
          </div>

          <Secao titulo="Contas a pagar" acao={{ rotulo: "Alterar", aoTocar: () => setPagFolha(true) }}>
            <div className="cel-cartao">
              <ul className="cmp-parc-lista">
                {f.parcelasFinal.map((p, k) => (
                  <li key={k}>
                    <div className="cmp-parc-info">
                      <strong>Parcela {k + 1} de {f.parcelasFinal.length}</strong>
                    </div>
                    <div className="cmp-parc-val">
                      <strong>{f.custoOculto ? "—" : brl(p.valor)}</strong>
                      <small>{dataBRd(p.vencimento)}</small>
                    </div>
                  </li>
                ))}
              </ul>
            </div>
          </Secao>

          <details className="cel-cartao cmp-recolhivel">
            <summary>
              Situação, frete e observações
              <CaretDown aria-hidden="true" />
            </summary>
            <div className="cmp-recolhivel-corpo">
              <Field label="Situação" req error={f.erros.situacao_id}>
                <Select value={f.situacao} onChange={(e) => f.alterar(f.setSituacao)(e.target.value)} options={(f.situacoes.data ?? []).map((s) => ({ value: s.id, label: s.nome }))} aria-label="Situação" />
                {f.sitAtual && <small className="lanca" data-testid="lanca">Ao salvar: <b>{LANCAMENTO_TEXTO[f.sitAtual.lancamento] ?? f.sitAtual.lancamento}</b></small>}
              </Field>
              <Field label="Data de emissão" req error={f.erros.data_emissao}>
                <Input type="date" value={f.emissao} onChange={(e) => f.alterar(f.setEmissao)(e.target.value)} aria-label="Data de emissão" />
              </Field>
              <Field label="Observações">
                <textarea rows={2} value={f.obs} onChange={(e) => f.alterar(f.setObs)(e.target.value)} placeholder="Sai impressa na compra" />
              </Field>
              <Field label="Observações internas">
                <textarea rows={2} value={f.obsInt} onChange={(e) => f.alterar(f.setObsInt)(e.target.value)} placeholder="Uso interno, não sai na impressão" />
              </Field>
            </div>
          </details>

          <Folha aberta={vincularIdx !== null && !!itemVinc} titulo="Vincular item da nota" onFechar={() => setVincularIdx(null)}>
            {itemVinc && vincularIdx !== null && (
              <div className="cmp-xml-acoes">
                <div>
                  <strong>{itemVinc.nome}</strong>
                  <p className="cmp-mudo">
                    Quantidade: {comUnidade(qtd(itemVinc.quantidade), itemVinc.unidade)}
                    {!f.custoOculto && ` · Custo: ${brl(itemVinc.custo_unit)}`}
                  </p>
                </div>
                <BuscaItem
                  tipo="produto"
                  uso="compra"
                  placeholder="Vincular a…"
                  onPick={(s) => {
                    f.vincularDaNota(itemVinc, vincularIdx, s);
                    setVincularIdx(null);
                  }}
                />
                {f.can("itens.produtos.criar") && (
                  <Button
                    type="button"
                    className="cel-bt primary alto largo"
                    carregando={f.resolvendo === vincularIdx}
                    disabled={f.resolvendo !== null}
                    onClick={async () => {
                      if (await f.cadastrarDaNota(itemVinc, vincularIdx)) setVincularIdx(null);
                    }}
                    data-testid="item-nfe-cadastrar"
                  >
                    Cadastrar como produto novo
                  </Button>
                )}
                <Button
                  type="button"
                  className="cel-bt alto largo"
                  disabled={f.resolvendo !== null}
                  onClick={async () => {
                    if (await f.ignorarDaNota(itemVinc, vincularIdx, false)) setVincularIdx(null);
                  }}
                  data-testid="item-nfe-ignorar"
                >
                  Ignorar (uso e consumo)
                </Button>
                <Button
                  type="button"
                  className="cel-bt alto largo"
                  disabled={f.resolvendo !== null}
                  onClick={async () => {
                    if (await f.ignorarDaNota(itemVinc, vincularIdx, true)) setVincularIdx(null);
                  }}
                  data-testid="item-nfe-ativo"
                >
                  Ativo imobilizado
                </Button>
              </div>
            )}
          </Folha>

          <Folha aberta={editItemIdx !== null && !!itemEdit} titulo={itemEdit?.nome ?? "Editar item"} onFechar={() => setEditItemIdx(null)}>
            {itemEdit && editItemIdx !== null && editorLinha(itemEdit, editItemIdx, itemEdit.tipo)}
          </Folha>

          <Folha aberta={pagFolha} titulo="Pagamento, frete e impostos" onFechar={() => setPagFolha(false)}>
            {blocoPagamento}
          </Folha>
        </Tela>
      </div>
    );
  }

  // ---------------- EDIÇÃO (ou modo completo vindo do XML): FormularioPartes ----------------
  if (id || editarCompleto) {
    return (
      <div className="cmp-cel" data-testid="compra-form-celular">
        {f.gerenteNode}
        <FormularioPartes
          nome={id ? `compra-editar:${id}` : "compra-nova"}
          titulo={id ? `Editar compra nº\u00a0${f.numero}` : `Nova ${f.cfg.nome}`}
          subtitulo={f.existente.data?.loja_nome ?? f.me.data?.loja_atual?.nome}
          aoVoltar={voltarLista}
          atual={parte}
          aoMudar={setParte}
          aoSalvar={() => f.salvar()}
          rotuloSalvar="Salvar compra"
          testidSalvar="salvar-compra"
          salvando={f.salvando}
          saida={saida}
          falta={
            !f.forn
              ? { texto: "Selecione o fornecedor", parte: "dados", ir: () => fornRef.current?.scrollIntoView({ block: "center" }) }
              : f.linhas.length === 0
                ? { texto: "Adicione um item", parte: "itens", ir: () => itensRef.current?.scrollIntoView({ block: "center" }) }
                : null
          }
          partes={[
            { id: "dados", titulo: "Dados", conteudo: blocoDados, comErro: errosDados },
            { id: "itens", titulo: `Itens (${f.linhas.length})`, conteudo: blocoItens, comErro: errosItens },
            { id: "pagamento", titulo: "Pagamento", conteudo: blocoPagamento, comErro: errosPag },
            { id: "obs", titulo: "Observações", conteudo: blocoObs },
          ]}
        />
      </div>
    );
  }

  // ---------------- NOVA COMPRA (Passos) ----------------
  return (
    <div className="cmp-cel" data-testid="compra-form-celular">
      {f.gerenteNode}
      <Passos
        nome={`compra-nova:${rota}`}
        titulo={`Nova ${f.cfg.nome}`}
        atual={passo}
        aoMudar={setPasso}
        aoVoltar={voltarLista}
        aoConcluir={() => f.salvar()}
        rotuloConcluir="Salvar compra"
        testidConcluir="salvar-compra"
        salvando={f.salvando}
        resumo={f.linhas.length > 0 ? { rotulo: contagem(f.linhas.length, "item", "itens"), valor: f.custoOculto ? "—" : brl(f.total) } : undefined}
        saida={saida}
        passos={[
          {
            id: "dados",
            titulo: "Dados",
            conteudo: blocoDados,
            falta: !f.forn ? { texto: "Selecione o fornecedor", ir: () => fornRef.current?.scrollIntoView({ block: "center" }) } : null,
          },
          {
            id: "itens",
            titulo: "Itens",
            conteudo: blocoItens,
            falta: f.linhas.length === 0 ? { texto: "Adicione um item", ir: () => itensRef.current?.scrollIntoView({ block: "center" }) } : null,
          },
          { id: "pagamento", titulo: "Pagamento", conteudo: blocoPagamento },
          { id: "revisao", titulo: "Revisão", conteudo: blocoObs },
        ]}
      />
    </div>
  );
}
