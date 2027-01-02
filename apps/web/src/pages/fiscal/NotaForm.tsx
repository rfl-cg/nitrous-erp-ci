import { CidadeInput } from "../../ui/CidadeInput";
import { useRecursosNFe } from "./recursos";
import { AvisoRecursoDesligado, RetencoesFederaisCampos, semVeiculoNemRetencao, temVeiculoOuRetencao, VeiculoERetencaoICMS, type RetencoesFederais } from "./TransporteExtras";
import { CampoCEST, CampoCFOP } from "../../ui/CodigosOficiais";
import { useLinhasComId } from "../../lib/useLinhasComId";
import { msgFixa, msgCampos } from "../../lib/erro";
import { acaoConflitoDeEdicao } from "../../lib/versao-edicao";
import { useIrParaErro } from "../../lib/ir-para-erro";
import { ApiError } from "@nitrous/api-client";
import { ArrowLeft, PaperPlaneTilt, PencilSimple, Plus, SlidersHorizontal, Trash } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { lazy, useEffect, useMemo, useRef } from "react";
import { EstadoDaTela, useAcaoUnicaDaTela, useEstadoDaTela, useIntencaoDaTela, VistaPorModo } from "../../lib/estado-da-tela";
import { cabecalhoIdempotencia } from "../../lib/idempotencia";
import { brl, dataHoraBR, digits, docAlfa, formatDoc, iniciais, limparCNPJ, contagem } from "../../lib/format";
import { novoId } from "../../lib/id";
import { dadosDaParte, enderecoPrincipal } from "../../lib/pessoa";
import { api, useCan, useLojaDaTela } from "../../lib/session";
import { decimalApi, pesoTela } from "../../lib/numeros";
import { Empty, Field, Input, Modal, Select, Spinner, Switch, useToast, ThAcoes } from "../../ui/ui";
import { ErroApoio, ErroCarregar, ErroOpcoes, erroDoDetalhe } from "../../ui/ErroCarregar";
import { OQUE } from "../../lib/nomes-apoio";
import { BuscaItem } from "../estoque/comum";
import { BuscaSelect, ORIGENS } from "../itens/comum";
import { useEmissao } from "./emissao";
import { LocaisNota, LocalEmbarque, localVazio, type Exportacao } from "./LocaisNota";
import { AjusteTotalModal, type NotaAjusteTotal } from "./AjusteTotal";
import { ATENDIMENTOS, ATIVIDADES_SN, DESTINOS, FINALIDADES, FRETES, INDICADORES_IE, MODELO, num, paraInputDataHora, useConfigFiscal, atendimentoComIntermediador, useGruposTrib, useIntermediadores, useNaturezas, type Destinatario, type LocalNota, type Modelo, type Nota, type NotaInput, type Transporte } from "./comum";
import { FORMAS_EMISSAO } from "./svc";
import { UFS } from "../../lib/uf";
import { buscarClientesCadastro, buscarFornecedores, buscarTransportadoras, useFormas } from "../../lib/listas-apoio";
import { radiosTeclado } from "../../ui/useAbasTeclado";
import { useDuplicidade } from "../cadastros/PessoaEtapas";
import { useEscritor } from "../../lib/useEscritor";
import { normalizarReceita, useCnpjAuto } from "../../lib/consulta-cnpj";
import { caberNoCadastro } from "../../lib/consulta-cnpj-mapa";
import { mesmoTexto } from "../../lib/auto-consulta";
import { useParteAuto } from "../../lib/useParteAuto";
import { CnpjStatus, JaCadastrado } from "../../ui/CnpjStatus";

type Linha = { dfe_referenciado?: NotaInput["itens"][number]["dfe_referenciado"]; key: string; item_id: string | null; grupo_id: string | null; descricao: string; codigo: string; ncm: string; cest: string; cfop: string; unidade: string; origem: string; quantidade: string; valor_unit: string; desconto: string; frete: string; seguro: string; outras: string; atividade_sn: string };
type Pagamento = { vencimento?: string; forma_id: string; valor: string; troco: string; autorizacao: string; transacao_id?: string };

export const novaLinha = (p: Partial<Linha> = {}): Linha => ({ key: novoId(), item_id: null, grupo_id: null, descricao: "", codigo: "", ncm: "", cest: "", cfop: "", unidade: "UN", origem: "", quantidade: "1", valor_unit: "", desconto: "", frete: "", seguro: "", outras: "", atividade_sn: "", ...p });
const destVazio = (): Destinatario => ({ documento: "", nome: "", indicador_ie: 9, ie: "", suframa: "", im: "", cep: "", logradouro: "", numero: "", complemento: "", bairro: "", cidade: "", codigo_municipio: "", uf: "", pais: "Brasil", telefone: "", email: "" });
const transpVazio = (modelo: Modelo): Transporte => ({ modalidade: modelo === 65 ? 9 : 0, volume: {} });
const dec = decimalApi;

const NotaFormCelular = lazy(() => import("./celular/NotaFormCelular"));

export function NotaForm({ modelo, id }: { modelo: Modelo; id?: string }) {
  return (
    <EstadoDaTela>
      <NotaFormVistas modelo={modelo} id={id} />
    </EstadoDaTela>
  );
}

/**
 * O formulário mora acima das duas vistas: girar o aparelho troca a vista sem perder o que o cadastro e a consulta de CNPJ e CEP
 * preencheram (destinatário, transportadora e locais), que é o que sai junto quando o documento muda. A conferência de
 * `?conferir=1` também não roda de novo na troca.
 */
function NotaFormVistas({ modelo, id }: { modelo: Modelo; id?: string }) {
  const liberar = useRef<() => void>(() => undefined);
  const f = useNotaForm(modelo, id, { antesDeSair: () => liberar.current() });
  return <VistaPorModo celular={<NotaFormCelular f={f} liberar={liberar} />} mesa={<NotaFormMesa f={f} />} />;
}

function NotaFormMesa({ f }: { f: NotaFormulario }) {
  const { modelo, id, M, can, naturezas, config, formas, naturezaId, ajustando, setAjustando, linhas, recursos, nat, ajustarTotal, salvar, salvando, t } = f;
  const antes = semFormulario(f);
  if (antes) return antes;

  return (
    <section className="view-form">
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">
            <Link to={M.rota} className="back">
              <ArrowLeft className="ic sm" /> {M.titulo}
            </Link>
          </div>
          <h1>{id ? `Editar ${M.nome}` : `Nova ${M.nome}`}</h1>
        </div>
      </div>
      {/* UX-51: naturezas, numeração da loja e formas de pagamento alimentam campos da nota: uma faixa só, antes dos botões de emitir (que não mudam) */}
      <ErroApoio consultas={[[naturezas, OQUE.naturezasOperacao], [config, OQUE.configFiscal], [formas, OQUE.formas], [recursos, "os recursos da NF-e"]]} />
      <div className="form-body" style={{ marginTop: 20, maxWidth: 1100 }}>
        <SecaoGerais f={f} />

        <SecaoDestinatario f={f} />

        <SecaoLocais f={f} />

        <SecaoProdutos f={f} />

        <SecaoTransporte f={f} />

        <SecaoPagamento f={f} />

        <SecaoTotais f={f} />

        <SecaoInformacoes f={f} />
      </div>
      <div className="savebar" style={{ marginLeft: 0, maxWidth: 1100 }}>
        <span className="muted">Cadastrar salva como rascunho: nada é enviado à Sefaz. {nat ? `${nat.nome} · ` : ""}{modelo === 65 ? "NFC-e" : "NF-e"}</span>
        <div className="actions">
          <Link to={M.rota} className="btn ghost">
            Cancelar
          </Link>
          <button className={`btn ${can("fiscal.notas.emitir") ? "" : "primary"}`} onClick={() => salvar()} disabled={salvando || !naturezaId || linhas.length === 0} data-testid="salvar-nota">
            {salvando ? "Salvando…" : id ? "Atualizar" : "Cadastrar"}
          </button>
          {can("fiscal.notas.emitir") && (
            <button className="btn primary" onClick={() => salvar(true)} disabled={salvando || !naturezaId || linhas.length === 0} data-testid="salvar-emitir-nota">
              <PaperPlaneTilt className="ic" />
              {salvando ? "Enviando…" : id ? "Atualizar e emitir" : "Cadastrar e emitir"}
            </button>
          )}
        </div>
      </div>

      {ajustando && <AjusteTotalModal totais={t} onFechar={() => setAjustando(false)} onAplicar={ajustarTotal} />}

      <JanelaTributacao f={f} />
    </section>
  );
}

/** O formulário da nota (nova ou rascunho), igual no computador e no celular. Tudo o que se digita fica no estado da tela,
 *  para sobreviver à troca de vista (giro do aparelho, janela estreitada). */
export function useNotaForm(modelo: Modelo, id?: string, opcoes?: { antesDeSair?: () => void }) {
  const k = `nota-form:${modelo}:${id ?? "nova"}:`;
  const M = MODELO[modelo];
  const nav = useNavigate();
  const qc = useQueryClient();
  const toast = useToast();
  const can = useCan();
  const envio = useEmissao(modelo);
  // a loja em que a nota foi aberta, mesmo que outra aba troque a sessão ou a vista mude (o digitado é dela)
  const lojaDaTela = useLojaDaTela();
  const [lojaGuardada, setLojaGuardada] = useEstadoDaTela(`${k}loja`, "");
  useEffect(() => {
    if (!lojaGuardada && lojaDaTela) setLojaGuardada(lojaDaTela);
  }, [lojaGuardada, lojaDaTela, setLojaGuardada]);
  const lojaId = lojaGuardada || lojaDaTela || undefined;
  // erro-silencioso: o gancho só devolve; `ErroApoio` na vista do computador e na do celular mostra o erro
  const naturezas = useNaturezas(lojaId, { enabled: !!lojaId });
  // erro-silencioso: o gancho só devolve; `JanelaTributacao`, usada pelas duas vistas, mostra o erro
  const gruposTrib = useGruposTrib();
  // erro-silencioso: o gancho só devolve; `ErroApoio` na vista do computador e na do celular mostra o erro
  const config = useConfigFiscal(lojaId, false, { enabled: !!lojaId });
  // erro-silencioso: o gancho só devolve; `ErroApoio` na vista do computador e na do celular mostra o erro
  const formas = useFormas();
  // Vínculo da transação de pagamento (grupo YC): só aparece com a chave ligada na loja (X-36)
  const vincula = !!config.data?.vincular_pagamento;
  // erro-silencioso: o gancho só devolve; `SecaoPagamento`, usada pelas duas vistas, mostra o erro
  const transacoes = useQuery({
    queryKey: ["fiscal-transacoes-pagamento", lojaId, "nota"],
    enabled: vincula && !!lojaId,
    queryFn: () => api.call(api.client.GET("/fiscal/transacoes-pagamento", { params: { query: { per_page: 200 } } })),
  });
  // erro-silencioso: o gancho só devolve; `semFormulario`, chamada pelas duas vistas, mostra o erro
  const existente = useQuery({ queryKey: ["fiscal-nota", modelo, id], enabled: !!id, queryFn: () => api.call(api.client.GET(`${M.api}/{id}` as "/fiscal/nfe/{id}", { params: { path: { id: id! } } })) });

  const devolucaoVinculada = Boolean(existente.data?.devolucao_venda_id || existente.data?.devolucao_compra_id);

  const [naturezaId, setNaturezaId] = useEstadoDaTela(`${k}naturezaId`, "");
  const [numero, setNumero] = useEstadoDaTela(`${k}numero`, "");
  const [emissao, setEmissao] = useEstadoDaTela(`${k}emissao`, () => paraInputDataHora());
  const [dataParada, setDataParada] = useEstadoDaTela(`${k}dataParada`, ""); // a data que o rascunho trazia, quando foi trocada pela de agora
  const [dataSaida, setDataSaida] = useEstadoDaTela(`${k}dataSaida`, "");
  const [ajustando, setAjustando] = useEstadoDaTela(`${k}ajustando`, false);
  const [tipoOp, setTipoOp] = useEstadoDaTela(`${k}tipoOp`, "1");
  const [finalidade, setFinalidade] = useEstadoDaTela(`${k}finalidade`, "1");
  const [consFinal, setConsFinal] = useEstadoDaTela(`${k}consFinal`, modelo === 65);
  const [presenca, setPresenca] = useEstadoDaTela(`${k}presenca`, "1");
  const [destino, setDestino] = useEstadoDaTela(`${k}destino`, "");
  const [intermediador, setIntermediador] = useEstadoDaTela(`${k}intermediador`, "0"); // "0" = sem intermediador; senão, o id do cadastro (indIntermed 1)
  const [idCadInt, setIdCadInt] = useEstadoDaTela(`${k}idCadInt`, "");
  const [refOn, setRefOn] = useEstadoDaTela(`${k}refOn`, false);
  const [refs, setRefs] = useEstadoDaTela(`${k}refs`, "");
  const [dest, setDest] = useEstadoDaTela<Destinatario>(`${k}dest`, () => destVazio());
  const [editDest, setEditDest] = useEstadoDaTela(`${k}editDest`, true);
  const [retirada, setRetirada] = useEstadoDaTela<LocalNota | null>(`${k}retirada`, null);
  const [entrega, setEntrega] = useEstadoDaTela<LocalNota | null>(`${k}entrega`, null);
  const [locaisSujos, setLocaisSujos] = useEstadoDaTela(`${k}locaisSujos`, false);
  const [exportacao, setExportacao] = useEstadoDaTela<Exportacao | null>(`${k}exportacao`, null);
  const [linhas, setLinhas] = useEstadoDaTela<Linha[]>(`${k}linhas`, []);
  const [transp, setTransp] = useEstadoDaTela<Transporte>(`${k}transp`, () => transpVazio(modelo));
  const [retFed, setRetFed] = useEstadoDaTela<RetencoesFederais | undefined>(`${k}retFed`, undefined);
  // erro-silencioso: o gancho só devolve; `ErroApoio` na vista do computador e na do celular mostra o erro
  const recursos = useRecursosNFe({ enabled: modelo === 55 });
  const [transpNome, setTranspNome] = useEstadoDaTela(`${k}transpNome`, "");
  // CNPJ e CEP do destinatário e o CNPJ da transportadora se consultam sozinhos (CNPJ-62); quem já tem cadastro pode ser escolhido
  const parteDest = useParteAuto<Destinatario>(dest, (m) => setDest((a) => ({ ...a, ...m })), { padroes: { indicador_ie: 9 }, soltar: { pessoa_id: undefined, orgao_publico: undefined } });
  // os locais de retirada e de entrega também: o que a consulta preencheu neles precisa sobreviver à troca de vista
  const autoRetirada = useParteAuto<LocalNota>(retirada ?? localVazio(), (m) => (setRetirada((a) => a && { ...a, ...m }), setLocaisSujos(true)), { nome: 60, email: 60 });
  const autoEntrega = useParteAuto<LocalNota>(entrega ?? localVazio(), (m) => (setEntrega((a) => a && { ...a, ...m }), setLocaisSujos(true)), { nome: 60, email: 60 });
  // ligar ou desligar o local começa sem memória do anterior
  const mudarRetirada = (v: LocalNota | null) => {
    if (!v || !retirada) autoRetirada.reiniciar();
    setRetirada(v);
    setLocaisSujos(true);
  };
  const mudarEntrega = (v: LocalNota | null) => {
    if (!v || !entrega) autoEntrega.reiniciar();
    setEntrega(v);
    setLocaisSujos(true);
  };
  const jaCliente = useDuplicidade("clientes", dest.documento, !dest.pessoa_id && editDest).duplicado;
  const jaFornecedor = useDuplicidade("fornecedores", dest.documento, !dest.pessoa_id && editDest).duplicado;
  const jaTransportadora = useDuplicidade("transportadoras", transp.documento, !transp.transportadora_id && transp.modalidade !== 9).duplicado;
  const transpRef = useRef(transp);
  transpRef.current = transp;
  // O que a consulta (ou o cadastro escolhido) pôs na transportadora sai junto com o número que o trouxe.
  const escritorTransp = useEscritor<Transporte>(transpRef, (m) => setTransp((a) => ({ ...a, ...m })));
  const soltarTransp = (mudancas: Partial<Transporte>) => {
    transpRef.current = { ...transpRef.current, ...mudancas };
    setTransp((a) => ({ ...a, ...mudancas }));
  };
  const cnpjTransp = useCnpjAuto({
    aoAchar: (receita) => {
      const r = normalizarReceita(receita);
      const { logradouro, numero, bairro, cidade, uf } = r.endereco;
      const endereco = [logradouro, numero, bairro].filter(Boolean).join(", ").slice(0, 120);
      escritorTransp.preencher({ nome: r.razao_social.slice(0, 150), endereco, cidade, uf });
    },
    aoSair: () => {
      escritorTransp.desfazer("documento");
      if (!transpRef.current.transportadora_id) return;
      soltarTransp({ transportadora_id: undefined });
      setTranspNome("");
    },
  });
  /** O cadastro escolhido (ou o do rascunho): o documento dele não se consulta, e o que veio dele sai junto. */
  const assumirTransp = (nome: string, documento: string) => {
    if (!documento) return;
    escritorTransp.assumir({ nome });
    cnpjTransp.assumir(documento);
  };
  /** Rascunho reaberto com transportadora do cadastro: o endereço gravado é dela, e sai junto quando ela sai. */
  const assumirTranspGravada = ({ nome, ie, endereco, cidade, uf, documento }: Transporte) => {
    // sem documento no cadastro não há consulta que o substitua: um CNPJ digitado depois só completa o que está vazio
    if (!documento) return;
    escritorTransp.assumir({ nome, ie, endereco, cidade, uf });
    cnpjTransp.assumir(documento);
  };
  const esquecerTransp = () => {
    escritorTransp.desfazer("documento");
    escritorTransp.esquecer();
    cnpjTransp.esquecer();
  };
  const escolherTransportadora = (p: { id: string; nome: string; documento?: string }) => {
    const documento = p.documento ?? "";
    // Mesmo número que já está no campo («usar o cadastro»): o endereço consultado é dela e fica.
    if (!documento || limparCNPJ(documento) !== limparCNPJ(transpRef.current.documento ?? "")) esquecerTransp();
    soltarTransp({ transportadora_id: p.id, nome: p.nome, documento });
    assumirTransp(p.nome, documento);
    setTranspNome(p.nome);
  };
  const limparTransportadora = () => {
    esquecerTransp();
    soltarTransp({ transportadora_id: undefined, nome: "", documento: "" });
    setTranspNome("");
  };
  const [pagOn, setPagOn] = useEstadoDaTela(`${k}pagOn`, modelo === 65);
  const [pags, setPags] = useEstadoDaTela<Pagamento[]>(`${k}pags`, []);
  const idsPags = useLinhasComId();
  const [info, setInfo] = useEstadoDaTela<string | null>(`${k}info`, null);
  const [infoFisco, setInfoFisco] = useEstadoDaTela(`${k}infoFisco`, "");
  const [editando, setEditando] = useEstadoDaTela<string | null>(`${k}editando`, null);
  const [erros, setErros] = useEstadoDaTela<Record<string, string>>(`${k}erros`, {});
  const irParaErro = useIrParaErro();
  // FIS-01: vindo do painel «Conferir antes de emitir» (?conferir=1), destaca nos campos o que a conferência apontou.
  const veioDaConferencia = !!id && new URLSearchParams(window.location.search).get("conferir") === "1";
  // no celular, «Corrigir a nota» também marca o campo da rejeição da Sefaz, que a conferência local nem sempre alcança
  const veioDaRejeicao = veioDaConferencia && new URLSearchParams(window.location.search).get("rejeicao") === "1";
  useEffect(() => {
    if (!veioDaConferencia || !existente.data) return;
    let vivo = true;
    const marcar = (problemas: { campo?: string; mensagem: string; correcao: string }[]) => {
      if (!vivo) return;
      const nota = existente.data;
      const recusado = veioDaRejeicao && nota ? campoRejeitado(nota) : null;
      const primeiro: Record<string, string> = recusado ? { [recusado[0]]: recusado[1] } : {};
      const campos: Record<string, string> = { ...primeiro };
      for (const p of problemas) if (p.campo && !campos[p.campo]) campos[p.campo] = `${p.mensagem} ${p.correcao}`;
      if (!problemas.length && !recusado) return;
      // o cadastro escolhido esconde os campos do destinatário, e as chaves só aparecem com o interruptor ligado
      if (recusado?.[0].startsWith("destinatario.")) setEditDest(true);
      if (recusado?.[0] === "nfe_referenciadas") setRefOn(true);
      setErros(campos);
      window.setTimeout(() => document.querySelector(".has-error")?.scrollIntoView({ block: "center" }), 150);
    };
    api.call(api.client.GET(`${M.api}/{id}/conferir` as "/fiscal/nfe/{id}/conferir", { params: { path: { id: id! } } }))
      .then((c) => marcar(c.problemas))
      .catch(() => marcar([])); // melhor-esforço: só destaca os campos; a conferência completa continua no painel da nota
    return () => { vivo = false; };
    // eslint-disable-next-line react-hooks/exhaustive-deps -- só ao abrir a nota vinda do painel
  }, [veioDaConferencia, existente.data?.id]);
  const [calc, setCalc] = useEstadoDaTela<Nota | null>(`${k}calc`, null);
  const [versao, setVersao] = useEstadoDaTela<string | undefined>(`${k}versao`, undefined);
  const [carregado, setCarregado] = useEstadoDaTela(`${k}carregado`, !id);

  // Nota existente: preenche a tela uma vez.
  useEffect(() => {
    const n = existente.data;
    if (!n || carregado) return;
    setNaturezaId(n.natureza_id ?? "");
    setNumero(String(n.numero));
    // A nota sai com a data do envio e os impostos mudam de um ano para o outro: rascunho de ano anterior abre com a data de agora.
    // Data de um ano adiante só existe digitada, e a contingência não muda a data na correção.
    const gravada = paraInputDataHora(n.emissao);
    const agora = paraInputDataHora();
    // A data do fato gerador do IBS/CBS é a do fuso da loja: com o navegador noutro fuso, é ela que diz o ano do rascunho.
    // Na devolução vinculada ela é a da nota de origem (as alíquotas vêm de lá), então só a emissão gravada conta.
    const vinculada = Boolean(n.devolucao_venda_id || n.devolucao_compra_id);
    const fato = (!vinculada && n.itens.map((i) => i.impostos.ibscbs.data_fato_gerador ?? "").find(Boolean)) || gravada;
    const trocar = n.forma_emissao === 1 && !n.emissao_incerta && (gravada.slice(0, 4) < agora.slice(0, 4) || fato.slice(0, 4) < agora.slice(0, 4));
    setEmissao(trocar ? agora : gravada);
    setDataParada(trocar ? dataHoraBR(n.emissao) : "");
    setDataSaida(n.data_saida ? paraInputDataHora(n.data_saida) : "");
    setTipoOp(String(n.tipo_operacao));
    setFinalidade(String(n.finalidade));
    setConsFinal(n.consumidor_final);
    setPresenca(String(n.presenca));
    setIntermediador(n.ind_intermed === 1 && n.intermediador_id ? n.intermediador_id : "0");
    setIdCadInt(n.ind_intermed === 1 ? n.id_cad_int_tran ?? "" : "");
    setDestino(n.devolucao_venda_id && !n.destinatario ? "" : String(n.destino));
    setRefOn(n.nfe_referenciadas.length > 0);
    setRefs(n.nfe_referenciadas.join("\n"));
    if (n.destinatario) (setDest({ ...destVazio(), ...n.destinatario }), setEditDest(!n.destinatario.pessoa_id && !n.destinatario.nome));
    // só o cadastro escolhido é substituível: o que a pessoa digitou no rascunho fica, mesmo que ela corrija o documento
    if (n.destinatario?.pessoa_id) {
      const { pessoa_id: _p, orgao_publico: _o, pais: _pais, ...dados } = n.destinatario;
      parteDest.escolher(dados);
    }
    setRetirada(n.retirada ? { ...localVazio(), ...n.retirada } : null);
    setEntrega(n.entrega ? { ...localVazio(), ...n.entrega } : null);
    setLocaisSujos(false);
    setExportacao(n.exportacao ?? null);
    setLinhas(n.itens.map((i) => novaLinha({ dfe_referenciado: i.dfe_referenciado, item_id: i.item_id, grupo_id: i.grupo_id, cfop: i.cfop, descricao: i.descricao, codigo: i.codigo, ncm: i.ncm, cest: i.cest, unidade: i.unidade, origem: String(i.origem), quantidade: i.quantidade, valor_unit: i.valor_unit, desconto: Number(i.desconto) ? i.desconto : "", frete: Number(i.frete) ? i.frete : "", seguro: Number(i.seguro) ? i.seguro : "", outras: Number(i.outras) ? i.outras : "", atividade_sn: i.atividade_sn ?? "" })));
    setTransp({ ...n.transporte, volume: { ...n.transporte.volume, peso_liquido: pesoTela(n.transporte.volume.peso_liquido), peso_bruto: pesoTela(n.transporte.volume.peso_bruto) } });
    setRetFed(n.retencoes_federais);
    setTranspNome(n.transporte.nome ?? "");
    if (n.transporte.transportadora_id) assumirTranspGravada(n.transporte);
    setPagOn(n.pagamentos.length > 0 || modelo === 65);
    setPags(n.pagamentos.map((p) => ({ vencimento: p.vencimento ?? "", forma_id: p.forma_id ?? "", valor: p.valor, troco: Number(p.troco) ? (p.troco ?? "") : "", autorizacao: p.autorizacao ?? "", transacao_id: p.transacao_id ?? undefined })));
    setInfo(n.info_complementar);
    setInfoFisco(n.info_fisco);
    setVersao(n.atualizado_em);
    setCarregado(true);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- copia o rascunho uma vez (`carregado`); as consultas são recriadas a cada desenho
  }, [existente.data, carregado, modelo]);

  // Natureza padrão na nota nova.
  const nat = (naturezas.data ?? []).find((x) => x.id === naturezaId);
  useEffect(() => {
    if (id || naturezaId || !lojaId || !naturezas.data) return;
    const disponiveis = naturezas.data;
    const tipos = modelo === 65 ? ["cupom_fiscal", "venda"] : ["venda", "venda_contribuinte"];
    const padrao = tipos.map((tipo) =>
      disponiveis.find((x) => x.padroes_por_loja?.some((p) => p.loja_id === lojaId && p.padrao === tipo))
      ?? disponiveis.find((x) => x.padrao === tipo),
    ).find(Boolean) ?? disponiveis[0];
    if (padrao) aplicarNatureza(padrao.id);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- natureza padrão só quando as naturezas chegam; a escolha da pessoa não é trocada
  }, [naturezas.data]);
  function aplicarNatureza(nid: string) {
    setNaturezaId(nid);
    const x = (naturezas.data ?? []).find((n) => n.id === nid);
    if (!x) return;
    setTipoOp(x.tipo === "entrada" ? "0" : "1");
    setFinalidade(String(x.finalidade));
    setConsFinal(modelo === 65 ? true : x.consumidor_final);
    setPresenca(String(x.atendimento || (modelo === 65 ? 1 : 0)));
    setDestino("");
    setInfo(null);
  }

  // CV-02: o indicador de intermediador existe nos atendimentos 1, 2, 3, 4 e 9 de nota de saída (NT 2020.006; B25c-10 e B25c-20).
  const comIntermediador = atendimentoComIntermediador(presenca) && tipoOp === "1";
  // erro-silencioso: o gancho só devolve; `SecaoGerais`, usada pelas duas vistas, mostra o erro
  const intermediadores = useIntermediadores(comIntermediador);
  const intermediadorEscolhido = intermediador !== "0" ? (intermediadores.data ?? []).find((i) => i.id === intermediador) : undefined;

  // «destino no exterior»: escolhido na nota ou, no automático, pelo estado do destinatário
  const embarqueCabe = modelo === 55 && tipoOp === "1" && (destino === "3" || (!destino && dest.uf === "EX"));
  const entrada: NotaInput = useMemo(() => {
    const d: Destinatario | undefined = dest.documento || dest.nome || dest.logradouro || dest.pessoa_id || dest.orgao_publico ? { ...dest, documento: docAlfa(dest.documento), cep: digits(dest.cep), codigo_municipio: digits(dest.codigo_municipio) } : undefined;
    return {
      natureza_id: naturezaId,
      numero: !id && numero ? Number(numero) : id ? Number(numero) || undefined : undefined,
      emissao,
      data_saida: modelo === 55 && dataSaida ? dataSaida : undefined,
      tipo_operacao: Number(tipoOp) as 0,
      finalidade: Number(finalidade) as 1,
      consumidor_final: consFinal,
      presenca: Number(presenca),
      ind_intermed: comIntermediador ? (intermediador === "0" ? 0 : 1) : undefined,
      intermediador_id: comIntermediador && intermediador !== "0" ? intermediador : undefined,
      id_cad_int_tran: comIntermediador && intermediador !== "0" && idCadInt.trim() ? idCadInt.trim() : undefined,
      destino: destino ? (Number(destino) as 1) : undefined,
      destinatario: d,
      retirada: modelo === 55 && retirada ? { ...retirada, documento: docAlfa(retirada.documento), cep: digits(retirada.cep ?? ""), codigo_municipio: digits(retirada.codigo_municipio ?? "") } : undefined,
      entrega: modelo === 55 && entrega ? { ...entrega, documento: docAlfa(entrega.documento), cep: digits(entrega.cep ?? ""), codigo_municipio: digits(entrega.codigo_municipio ?? "") } : undefined,
      exportacao: embarqueCabe && exportacao ? exportacao : undefined,
      itens: linhas.map((l) => ({
        dfe_referenciado: l.dfe_referenciado,
        item_id: l.item_id ?? undefined,
        grupo_id: l.grupo_id ?? undefined,
        descricao: l.descricao,
        codigo: l.codigo,
        ncm: digits(l.ncm),
        cest: digits(l.cest),
        cfop: l.cfop,
        unidade: l.unidade,
        origem: l.origem === "" ? undefined : Number(l.origem),
        quantidade: dec(l.quantidade || "0"),
        valor_unit: l.valor_unit === "" ? undefined : dec(l.valor_unit),
        desconto: dec(l.desconto),
        frete: dec(l.frete),
        seguro: dec(l.seguro),
        outras: dec(l.outras),
        atividade_sn: (l.atividade_sn || undefined) as NotaInput["itens"][number]["atividade_sn"],
      })),
      // o que se digita com vírgula vai com ponto; o ICMS retido quem calcula é o servidor
      transporte: transp.retencao_icms ? { ...transp, retencao_icms: { ...transp.retencao_icms, servico: dec(transp.retencao_icms.servico), base: dec(transp.retencao_icms.base), aliquota: dec(transp.retencao_icms.aliquota), icms: undefined } } : transp,
      retencoes_federais: retFed && (Object.fromEntries(Object.entries(retFed).map(([k, v]) => [k, v ? dec(v) : ""])) as RetencoesFederais),
      pagamentos: pagOn ? pags.map((p) => ({ vencimento: p.vencimento || undefined, forma_id: p.forma_id || undefined, valor: dec(p.valor || "0"), troco: dec(p.troco), autorizacao: p.autorizacao, transacao_id: p.transacao_id || undefined })) : [],
      nfe_referenciadas: refOn ? refs.split(/[\s,;]+/).map(digits).filter(Boolean) : [],
      info_complementar: info ?? undefined,
      info_fisco: infoFisco,
    };
  }, [naturezaId, numero, emissao, dataSaida, tipoOp, finalidade, consFinal, presenca, comIntermediador, intermediador, idCadInt, destino, dest, retirada, entrega, modelo, linhas, transp, pagOn, pags, refOn, refs, info, infoFisco, id, retFed, exportacao, embarqueCabe]);

  const paraCalcular = (): NotaInput => ({ ...entrada, loja_id: existente.data?.loja_id ?? lojaId, retirada: undefined, entrega: undefined, exportacao: undefined, retencoes_federais: undefined, transporte: semVeiculoNemRetencao(transp) });
  // Impostos e totais calculados no servidor (fonte da verdade), com pequeno atraso.
  const seq = useRef(0);
  useEffect(() => {
    if (devolucaoVinculada) {
      setCalc(existente.data ?? null);
      return;
    }
    if (!naturezaId || linhas.length === 0 || !carregado) {
      setCalc(null);
      return;
    }
    const n = ++seq.current;
    const t = setTimeout(() => {
      api
        .call(api.client.POST(`${M.api}/calcular` as "/fiscal/nfe/calcular", { body: paraCalcular() })) // os locais não mudam impostos nem totais
        .then((r) => n === seq.current && setCalc(r))
        .catch(() => n === seq.current && setCalc(null));
    }, 400);
    return () => clearTimeout(t);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- recalcula só quando muda a entrada (que já reúne natureza e linhas)
  }, [entrada, carregado, devolucaoVinculada, existente.data, lojaId]);

  const setL = (key: string, p: Partial<Linha>) => setLinhas((ls) => ls.map((l) => (l.key === key ? { ...l, ...p } : l)));
  const escolherPessoa = async (p: { id: string; papel: string }) => {
    try {
      const rota = p.papel === "fornecedor" ? "/fornecedores/{id}" : "/clientes/{id}";
      const x = await api.call(api.client.GET(rota as "/clientes/{id}", { params: { path: { id: p.id } } }));
      const parte = dadosDaParte(x, enderecoPrincipal(x.enderecos));
      const dados = { ...parte, indicador_ie: (x.tipo_contribuinte ?? 9) as 9, ie: x.ie ?? "", suframa: x.suframa ?? "" };
      parteDest.escolher(dados);
      setDest({ ...destVazio(), ...dados, pessoa_id: x.id, orgao_publico: x.orgao_publico });
      setEditDest(false);
    } catch (e) {
      toast(msgFixa(e, "Não foi possível carregar o cadastro."), "erro");
    }
  };
  const d = (k: keyof Destinatario, v: string | number) => setDest({ ...dest, [k]: v });
  // Mudar ou limpar a saída tira o erro que o servidor apontou nela.
  const mudarSaida = (v: string) => {
    setDataSaida(v);
    setErros(({ data_saida: _, ...resto }) => resto);
  };

  // «Ajustar total»: o servidor rateia e devolve os itens; as linhas ficam com os valores de cada um, como se digitados.
  const ajustarTotal = async (ajuste: NotaAjusteTotal) => {
    try {
      const r = await api.call(api.client.POST(`${M.api}/calcular` as "/fiscal/nfe/calcular", { body: { ...paraCalcular(), ajuste_total: ajuste } }));
      setLinhas((ls) => ls.map((l, i) => ({ ...l, ...Object.fromEntries((Object.keys(ajuste) as (keyof NotaAjusteTotal)[]).map((k) => [k, Number(r.itens[i]?.[k]) ? r.itens[i][k] : ""])) })));
      return null;
    } catch (e) {
      toast(e instanceof ApiError ? msgCampos(e) : "Não foi possível ajustar o total agora.", "erro");
      return e instanceof ApiError ? e.fields : {};
    }
  };

  // GRAVA-77: a resposta perdida no cadastro é reenviada com a mesma chave e não reserva outro número
  const intencao = useIntencaoDaTela(`${k}criar`);
  const { executar: salvar, ocupado: salvando } = useAcaoUnicaDaTela(`${k}salvar`, async (emitir?: boolean) => {
    setErros({});
    try {
      const n = id
        ? await api.call(api.client.PUT(`${M.api}/{id}` as "/fiscal/nfe/{id}", { params: { path: { id } }, body: { ...entrada, versao } }))
        : await intencao(entrada, (chave) => api.call(api.client.POST(M.api as "/fiscal/nfe", { params: { header: cabecalhoIdempotencia(chave) }, body: entrada })));
      qc.invalidateQueries({ queryKey: ["fiscal-notas"] });
      qc.invalidateQueries({ queryKey: ["fiscal-nota", modelo, n.id] });
      qc.invalidateQueries({ queryKey: ["fiscal-config"] });
      toast(id ? `${M.nome} nº ${n.numero} atualizada` : `Rascunho da ${M.nome} nº ${n.numero} criado`);
      // "Cadastrar e emitir": o rascunho já está salvo; o resultado da SEFAZ (ou a validação que impediu o envio) aparece na própria nota
      if (emitir) await envio.emitir(n.id);
      opcoes?.antesDeSair?.();
      nav({ to: `${M.rota}/$id`, params: { id: n.id } });
    } catch (e) {
      // a resposta pode ter se perdido depois de o rascunho ser gravado: a lista é relida
      void qc.invalidateQueries({ queryKey: ["fiscal-notas"] });
      if (e instanceof ApiError) {
        setErros(e.fields);
        toast(msgCampos(e), "erro", acaoConflitoDeEdicao(e));
        irParaErro();
      } else toast("Não foi possível salvar agora.", "erro");
    }
  });

  const t = calc?.totais;
  // Peso somado dos itens (igual à marca do servidor) acompanha a soma que o cálculo acabou de fazer.
  const valorVolume = (k: "quantidade" | "especie" | "marca" | "numeracao" | "peso_liquido" | "peso_bruto") => {
    const v = transp.volume[k] ?? "";
    if (k !== "peso_liquido" && k !== "peso_bruto") return v;
    return calc && transp.volume[`${k}_itens`] === dec(v) ? pesoTela(calc.transporte.volume[k]) ?? "" : v;
  };
  const itemEdit = linhas.findIndex((l) => l.key === editando);
  const linhaEdit = itemEdit >= 0 ? linhas[itemEdit] : null;
  const calcEdit = itemEdit >= 0 ? calc?.itens[itemEdit] : undefined;
  const proximo = (modelo === 65 ? (config.data?.nfce.ultimo ?? 0) : (config.data?.nfe.ultimo ?? 0)) + 1;
  const serie = modelo === 65 ? config.data?.nfce.serie : config.data?.nfe.serie;
  const somaPag = pags.reduce((s, p) => s + num(dec(p.valor)) - num(dec(p.troco)), 0);
  const e = (k: string) => erros[k];
  return { modelo, id, M, nav, qc, toast, can, envio, lojaId, naturezas, gruposTrib, config, formas, vincula, transacoes, existente, devolucaoVinculada, naturezaId, setNaturezaId, numero, setNumero, emissao, setEmissao, dataParada, setDataParada, dataSaida, setDataSaida, ajustando, setAjustando, tipoOp, setTipoOp, finalidade, setFinalidade, consFinal, setConsFinal, presenca, setPresenca, destino, setDestino, intermediador, setIntermediador, idCadInt, setIdCadInt, refOn, setRefOn, refs, setRefs, dest, setDest, editDest, setEditDest, retirada, setRetirada, entrega, setEntrega, locaisSujos, setLocaisSujos, exportacao, setExportacao, linhas, setLinhas, transp, setTransp, retFed, setRetFed, recursos, transpNome, setTranspNome, parteDest, jaCliente, jaFornecedor, jaTransportadora, transpRef, escritorTransp, soltarTransp, cnpjTransp, assumirTransp, esquecerTransp, escolherTransportadora, limparTransportadora, pagOn, setPagOn, pags, setPags, idsPags, info, setInfo, infoFisco, setInfoFisco, editando, setEditando, erros, setErros, irParaErro, veioDaConferencia, calc, setCalc, versao, setVersao, carregado, setCarregado, nat, aplicarNatureza, comIntermediador, intermediadores, intermediadorEscolhido, embarqueCabe, entrada, paraCalcular, seq, autoRetirada, autoEntrega, mudarRetirada, mudarEntrega, setL, escolherPessoa, d, mudarSaida, ajustarTotal, salvar, salvando, t, valorVolume, itemEdit, linhaEdit, calcEdit, proximo, serie, somaPag, e };
}

export type NotaFormulario = ReturnType<typeof useNotaForm>;

/**
 * O campo que a rejeição da Sefaz aponta (catálogo do servidor), com o texto ao lado dele; nulo quando não há um campo certo.
 * No item, o número vem do retorno («[nItem: N]»); sem ele, só a nota de um item tem item certo.
 */
export function campoRejeitado(n: Nota): [campo: string, texto: string] | null {
  const r = n.status === "rejeitada" ? n.rejeicao : undefined;
  if (!r?.campo) return null;
  let campo = r.campo;
  if (campo.startsWith("itens[].")) {
    const informado = n.motivo.match(/nItem:\s*(\d+)/)?.[1];
    const i = informado ? Number(informado) - 1 : n.itens.length === 1 ? 0 : -1;
    if (i < 0 || i >= n.itens.length) return null;
    campo = campo.replace("[]", `[${i}]`);
  }
  return [campo, `${r.causa} ${r.correcao}`];
}

/** Enquanto carrega, se falhar ou se a nota já não puder ser editada; `null` quando o formulário pode aparecer. */
export function semFormulario(f: NotaFormulario) {
  const { id, existente, M } = f;
  if (id && existente.isLoading) return <Spinner />;
  if (id && erroDoDetalhe(existente)) return <ErroCarregar q={existente} oque="a nota" />;
  if (id && existente.data && !existente.data.editavel)
    return <Empty title="Esta nota já foi emitida e não pode ser editada." text="Para alterar, use a carta de correção, cancele ou duplique a nota." action={<Link to={`${M.rota}/$id`} params={{ id }} className="btn">Ver a nota</Link>} />;
  return null;
}

export function SecaoGerais({ f }: { f: NotaFormulario }) {
  const { modelo, id, naturezas, existente, devolucaoVinculada, naturezaId, numero, setNumero, emissao, setEmissao, dataParada, dataSaida, tipoOp, setTipoOp, finalidade, setFinalidade, consFinal, setConsFinal, presenca, setPresenca, destino, setDestino, intermediador, setIntermediador, idCadInt, setIdCadInt, refOn, setRefOn, refs, setRefs, erros, aplicarNatureza, comIntermediador, intermediadores, intermediadorEscolhido, mudarSaida, proximo, serie, e } = f;
  return (
    <>
        <section className="fsec reveal">
          <header>
            <h2>Dados gerais</h2>
            <p>{devolucaoVinculada ? "A natureza, os produtos e as referências vêm da devolução registrada." : "A natureza da operação preenche os demais campos; os valores preenchidos aparecem abaixo e podem ser alterados."}</p>
          </header>
          <div className="fgrid g4">
            <Field label="Natureza da operação" req span={2} error={e("natureza_id")}>
              <Select disabled={devolucaoVinculada} value={naturezaId} onChange={(ev) => aplicarNatureza(ev.target.value)} placeholder="Selecione a natureza" options={(naturezas.data ?? []).map((n) => ({ value: n.id, label: `${n.cfop_interno} - ${n.nome}` }))} aria-label="Natureza da operação" data-testid="natureza" />
            </Field>
            <Field label="Data e hora de emissão" req error={e("emissao")} hint={dataParada ? `Era ${dataParada}. A nota é emitida com a data do envio e os impostos variam conforme o ano: salve para recalcular.` : undefined}>
              <Input type="datetime-local" value={emissao} onChange={(ev) => setEmissao(ev.target.value)} aria-label="Data e hora de emissão" />
            </Field>
            <Field label={`Número · série ${serie ?? ""}`} hint={id ? undefined : `Vazio = próximo (${proximo})`} error={e("numero")}>
              <Input className="num" value={numero} placeholder={String(proximo)} onChange={(ev) => setNumero(digits(ev.target.value))} aria-label="Número da nota" />
            </Field>
            {modelo === 55 && (
              /* como="div": o botão dentro do campo não pode ser acionado pelo toque no título */
              <Field como="div" label="Data e hora de saída" hint={tipoOp === "1" ? "Vazio = não informa. Horário anterior ao do envio é rejeitado pela SEFAZ." : "Vazio = não informa"} error={e("data_saida")}>
                <Input type="datetime-local" value={dataSaida} onChange={(ev) => mudarSaida(ev.target.value)} aria-label="Data e hora de saída" />
                {dataSaida && (
                  <button type="button" className="btn sm" style={{ alignSelf: "flex-start", marginTop: 6 }} onClick={() => mudarSaida("")} data-testid="saida-na-emissao">
                    Usar a hora da emissão
                  </button>
                )}
              </Field>
            )}
          </div>
          <div className="fis-chips">
            <Field label="Tipo">
              <Select value={tipoOp} onChange={(ev) => setTipoOp(ev.target.value)} options={[{ value: "1", label: "Saída" }, { value: "0", label: "Entrada" }]} aria-label="Tipo" disabled={modelo === 65 || devolucaoVinculada} />
            </Field>
            <Field label="Consumidor final">
              <Select value={consFinal ? "1" : "0"} onChange={(ev) => setConsFinal(ev.target.value === "1")} options={[{ value: "1", label: "Sim" }, { value: "0", label: "Não" }]} aria-label="Consumidor final" disabled={modelo === 65} />
            </Field>
            <Field label="Finalidade">
              <Select value={finalidade} onChange={(ev) => setFinalidade(ev.target.value)} options={FINALIDADES} aria-label="Finalidade" disabled={modelo === 65 || devolucaoVinculada} />
            </Field>
            <Field label="Atendimento">
              <Select value={presenca} onChange={(ev) => (setPresenca(ev.target.value), ev.target.value === "1" && (setIntermediador("0"), setIdCadInt("")))} options={ATENDIMENTOS} aria-label="Atendimento" />
            </Field>
            {comIntermediador && (
              <>
                <Field label="Intermediador" hint={intermediador === "0" ? (presenca === "1" ? "Venda sem marketplace" : "Site ou plataforma própria") : "Marketplace ou plataforma de terceiros"} error={erros.intermediador_id ?? erros.ind_intermed}>
                  <Select value={intermediador} onChange={(ev) => (setIntermediador(ev.target.value), setIdCadInt(""))} options={[{ value: "0", label: "Sem intermediador" }, ...(intermediadores.data ?? []).map((i) => ({ value: i.id, label: i.nome }))]} aria-label="Intermediador" />
                  <ErroApoio consultas={[[intermediadores, OQUE.intermediadores]]} />
                </Field>
                {intermediadorEscolhido && (
                  <Field label="Identificador no intermediador" hint="Vazio = o do cadastro" error={erros.id_cad_int_tran}>
                    <Input value={idCadInt} placeholder={intermediadorEscolhido.id_cad_int_tran} maxLength={60} onChange={(ev) => setIdCadInt(ev.target.value)} aria-label="Identificador no intermediador" />
                  </Field>
                )}
              </>
            )}
            <Field label="Destino" hint={destino ? undefined : "Pelo estado do destinatário"}>
              <Select value={destino} onChange={(ev) => setDestino(ev.target.value)} placeholder="Automático" options={DESTINOS} aria-label="Destino" disabled={modelo === 65 || devolucaoVinculada} />
            </Field>
            <Field label="Forma de emissão">
              <Select value={String(existente.data?.forma_emissao ?? 1)} onChange={() => {}} options={FORMAS_EMISSAO} aria-label="Forma de emissão" disabled />
            </Field>
          </div>
          {modelo === 55 && !devolucaoVinculada && (
            <div className={`cfg-row ${e("nfe_referenciadas") ? "has-error" : ""}`} style={{ marginTop: 8 }}>
              <div>
                <b>Possui NF referenciada</b>
                {e("nfe_referenciadas") && <small className="err">{e("nfe_referenciadas")}</small>}
                <small>Informe as chaves de acesso (44 caracteres), uma por linha.</small>
              </div>
              <Switch checked={refOn} onChange={setRefOn} label="Possui NF referenciada" />
            </div>
          )}
          {refOn && <textarea readOnly={devolucaoVinculada} rows={2} style={{ width: "100%", marginTop: 8 }} value={refs} onChange={(ev) => setRefs(ev.target.value)} aria-label="Chaves referenciadas" />}
        </section>

    </>
  );
}

export function SecaoDestinatario({ f }: { f: NotaFormulario }) {
  const { modelo, dest, setDest, editDest, setEditDest, parteDest, jaCliente, jaFornecedor, escolherPessoa, d, e } = f;
  // o nome já preenchido não é trocado pela consulta: quando é de outra razão social, a linha do CNPJ avisa
  const razao = parteDest.estado.fase === "achou" ? caberNoCadastro({ razao_social: normalizarReceita(parteDest.estado.dados).razao_social }).razao_social : "";
  const nomeMantido = razao && dest.nome && !mesmoTexto(dest.nome, razao) ? "Confira a razão social antes de salvar." : "";
  return (
    <>
        <section className="fsec reveal">
          <header>
            <h2>Destinatário</h2>
            <p>{modelo === 65 ? "Opcional: o consumidor pode não ser identificado." : "Busque um cliente ou fornecedor, ou preencha os dados manualmente."}</p>
          </header>
          <div className="addrow" style={{ marginTop: 0 }}>
            <BuscaSelect<{ id: string; nome: string; papel: string; documento?: string }>
              label="Buscar cliente ou fornecedor"
              placeholder="Cliente ou fornecedor: digite para buscar"
              buscar={async (q, sinal) => {
                const [c, f] = await Promise.all([
                  buscarClientesCadastro(q, sinal, 6).then((r) => r.map((p) => ({ id: p.id, nome: p.nome, papel: "cliente", documento: p.documento }))),
                  buscarFornecedores(q, sinal, 6).then((r) => r.map((p) => ({ id: p.id, nome: p.nome, papel: "fornecedor", documento: p.documento }))),
                ]);
                return [...c, ...f];
              }}
              render={(p) => (
                <>
                  {p.nome}
                  <small>
                    {p.papel} · {formatDoc(p.documento)}
                  </small>
                </>
              )}
              onPick={escolherPessoa}
            />
          </div>
          {modelo === 65 && (
            <div className="toggle-row">
              <b>Destinatário da administração pública</b>
              <Switch checked={!!dest.orgao_publico} onChange={(v) => setDest((anterior) => ({ ...anterior, orgao_publico: v }))} label="Destinatário da administração pública" />
            </div>
          )}
          {dest.pessoa_id && !editDest ? (
            <div className="fis-dest-resumo" style={{ marginTop: 12 }}>
              <span className="av">{iniciais(dest.nome ?? "")}</span>
              <div style={{ flex: 1 }}>
                <b>{dest.nome}</b>
                <small>
                  {formatDoc(dest.documento)} · IE {dest.ie || "—"} · {INDICADORES_IE.find((x) => x.value === String(dest.indicador_ie))?.label}
                </small>
                <small>{[dest.logradouro, dest.numero, dest.bairro, dest.cidade, dest.uf].filter(Boolean).join(", ")}</small>
              </div>
              <button className="btn" onClick={() => setEditDest(true)}>
                <PencilSimple className="ic" />
                Editar
              </button>
              <button className="icon-btn" onClick={() => (parteDest.reiniciar(), setDest(destVazio()), setEditDest(true))} aria-label="Limpar destinatário">
                <Trash className="ic" />
              </button>
            </div>
          ) : (
            <div className="fgrid g4" style={{ marginTop: 12 }}>
              <Field como="div" label="CPF ou CNPJ" req={modelo === 55} error={e("destinatario.documento")}>
                <Input kind="cpfcnpj" value={dest.documento} onChange={(ev) => (d("documento", ev.target.value), parteDest.digitarDocumento(ev.target.value))} aria-label="CPF ou CNPJ do destinatário" />
                <CnpjStatus estado={parteDest.estado} onBuscarDeNovo={parteDest.buscarDeNovo} mantido={nomeMantido} />
                {jaCliente && !dest.pessoa_id && <JaCadastrado papel="cliente" nome={jaCliente.nome} onUsar={() => void escolherPessoa({ id: jaCliente.id, papel: "cliente" })} />}
                {jaFornecedor && !jaCliente && !dest.pessoa_id && <JaCadastrado papel="fornecedor" nome={jaFornecedor.nome} onUsar={() => void escolherPessoa({ id: jaFornecedor.id, papel: "fornecedor" })} />}
              </Field>
              <Field label="Razão social ou nome" req={modelo === 55} span={2} error={e("destinatario.nome")}>
                <Input value={dest.nome} onChange={(ev) => d("nome", ev.target.value)} aria-label="Razão social do destinatário" />
              </Field>
              <Field label="Tipo de contribuinte">
                <Select value={String(dest.indicador_ie)} onChange={(ev) => d("indicador_ie", Number(ev.target.value))} options={INDICADORES_IE} aria-label="Tipo de contribuinte" />
              </Field>
              <Field label="Inscrição estadual" error={e("destinatario.ie")}>
                <Input value={dest.ie} onChange={(ev) => d("ie", ev.target.value)} aria-label="Inscrição estadual" />
              </Field>
              <Field label="Inscrição SUFRAMA">
                <Input value={dest.suframa} onChange={(ev) => d("suframa", ev.target.value)} aria-label="Inscrição SUFRAMA" />
              </Field>
              <Field label="Inscrição municipal">
                <Input value={dest.im} onChange={(ev) => d("im", ev.target.value)} aria-label="Inscrição municipal" />
              </Field>
              <Field label="CEP" error={e("destinatario.cep")}>
                <Input kind="cep" value={dest.cep} onChange={(ev) => (d("cep", ev.target.value), parteDest.digitarCEP(ev.target.value))} aria-label="CEP" />
              </Field>
              <Field label="Logradouro" span={2}>
                <Input value={dest.logradouro} onChange={(ev) => d("logradouro", ev.target.value)} aria-label="Logradouro" />
              </Field>
              <Field label="Número">
                <Input value={dest.numero} onChange={(ev) => d("numero", ev.target.value)} aria-label="Número do endereço" />
              </Field>
              <Field label="Complemento">
                <Input value={dest.complemento} onChange={(ev) => d("complemento", ev.target.value)} aria-label="Complemento" />
              </Field>
              <Field label="Bairro">
                <Input value={dest.bairro} onChange={(ev) => d("bairro", ev.target.value)} aria-label="Bairro" />
              </Field>
              <Field label="Cidade">
                <CidadeInput value={dest.cidade ?? ""} uf={dest.uf} aria-label="Cidade" aoTexto={(v) => setDest({ ...dest, cidade: v, codigo_municipio: "" })} aoEscolher={(m) => setDest({ ...dest, cidade: m.nome, uf: m.uf, codigo_municipio: m.codigo })} />
              </Field>
              <Field label="Código IBGE do município" hint="7 números" error={e("destinatario.codigo_municipio")}>
                <Input value={dest.codigo_municipio} onChange={(ev) => d("codigo_municipio", ev.target.value)} aria-label="Código IBGE do município" />
              </Field>
              <Field label="Estado" error={e("destinatario.uf")}>
                <Select value={dest.uf} onChange={(ev) => d("uf", ev.target.value)} placeholder="UF" options={UFS.map((u) => ({ value: u, label: u }))} aria-label="Estado" />
              </Field>
              <Field label="País">
                <Input value={dest.pais} onChange={(ev) => d("pais", ev.target.value)} aria-label="País" />
              </Field>
              <Field label="Telefone">
                <Input kind="telefone" value={dest.telefone} onChange={(ev) => d("telefone", ev.target.value)} aria-label="Telefone" />
              </Field>
              <Field label="E-mail" span={2}>
                <Input kind="email" value={dest.email} onChange={(ev) => d("email", ev.target.value)} aria-label="E-mail do destinatário" />
              </Field>
            </div>
          )}
        </section>

    </>
  );
}

/** Retirada, entrega e local de embarque. */
export function SecaoLocais({ f }: { f: NotaFormulario }) {
  const { modelo, id, devolucaoVinculada, retirada, entrega, mudarRetirada, mudarEntrega, autoRetirada, autoEntrega, locaisSujos, exportacao, setExportacao, recursos, embarqueCabe, e } = f;
  return (
    <>
        {modelo === 55 && !devolucaoVinculada && (
          <LocaisNota
            retirada={retirada}
            entrega={entrega}
            onRetirada={mudarRetirada}
            onEntrega={mudarEntrega}
            auto={{ retirada: autoRetirada, entrega: autoEntrega }}
            erro={e}
            notaId={id}
            salva={!locaisSujos}
          />
        )}
        {embarqueCabe && !devolucaoVinculada && (recursos.data?.local_embarque || exportacao) && <LocalEmbarque valor={exportacao} onChange={setExportacao} erro={e} />}

    </>
  );
}

export function SecaoProdutos({ f }: { f: NotaFormulario }) {
  const { devolucaoVinculada, linhas, setLinhas, setEditando, calc, setL, t, e } = f;
  return (
    <>
        <section className="fsec reveal">
          <header>
            <h2>Produtos</h2>
            <p>{devolucaoVinculada ? "Quantidades e tributos proporcionais aos itens devolvidos." : "Produtos da nota; o lápis abre a tributação de cada item."}</p>
          </header>
          {linhas.length > 0 && (
            <div className="table-wrap">
              <table aria-label="Produtos" className="itab">
                <thead>
                  <tr>
                    <th>#</th>
                    <th>Descrição</th>
                    <th className="r">Quantidade</th>
                    <th className="r">Valor</th>
                    <th className="r">Subtotal</th>
                    <th>CFOP</th>
                    <ThAcoes />
                  </tr>
                </thead>
                <tbody>
                  {linhas.map((l, i) => {
                    const c = calc?.itens[i];
                    return (
                      <tr key={l.key} data-testid="linha-produto-nota">
                        <td>{i + 1}</td>
                        <td className="nome">
                          {l.item_id ? (
                            <>
                              <b>{l.descricao}</b>
                              <small>
                                {l.codigo} · NCM {l.ncm || "—"}
                              </small>
                            </>
                          ) : (
                            <input className="cell txt" value={l.descricao} onChange={(ev) => setL(l.key, { descricao: ev.target.value })} aria-label={`Descrição do item ${i + 1}`} placeholder="Descrição do produto" />
                          )}
                          {e(`itens[${i}].descricao`) && <small className="err">{e(`itens[${i}].descricao`)}</small>}
                        </td>
                        <td className="r">
                          <input className="cell num" inputMode="decimal" readOnly={devolucaoVinculada} value={l.quantidade} onChange={(ev) => setL(l.key, { quantidade: ev.target.value })} aria-label={`Quantidade do item ${i + 1}`} />
                          {e(`itens[${i}].quantidade`) && <small className="err">{e(`itens[${i}].quantidade`)}</small>}
                        </td>
                        <td className="r">
                          <input className="cell num" inputMode="decimal" readOnly={devolucaoVinculada} value={l.valor_unit} onChange={(ev) => setL(l.key, { valor_unit: ev.target.value })} aria-label={`Valor do item ${i + 1}`} />
                        </td>
                        <td className="r num">{brl(c?.subtotal ?? num(dec(l.quantidade)) * num(dec(l.valor_unit)))}</td>
                        <td className="mono">{l.cfop || c?.cfop || "—"}</td>
                        <td>
                          {!devolucaoVinculada && <div className="row-act">
                            <button className="icon-btn" onClick={() => setEditando(l.key)} aria-label={`Tributação do item ${i + 1}`}>
                              <PencilSimple className="ic" />
                            </button>
                            <button className="icon-btn" onClick={() => setLinhas(linhas.filter((x) => x.key !== l.key))} aria-label={`Remover item ${i + 1}`}>
                              <Trash className="ic" />
                            </button>
                          </div>}
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
          )}
          {!devolucaoVinculada && <div className="addrow">
            <BuscaItem tipo="produto" onPick={(s) => setLinhas((ls) => [...ls, novaLinha({ item_id: s.id, descricao: s.nome, codigo: s.codigo, unidade: s.unidade_sigla || "UN", valor_unit: s.valor })])} />
            <button className="btn ghost" onClick={() => setLinhas([...linhas, novaLinha()])} data-testid="item-manual">
              <Plus className="ic" />
              Item sem cadastro
            </button>
          </div>}
          {e("itens") && <small className="err">{e("itens")}</small>}
          {t && (
            <div className="tot-line">
              <span>{contagem(linhas.length, "produto", "produtos")}</span>
              <span>
                Total dos produtos <b>{brl(t.produtos)}</b>
              </span>
            </div>
          )}
        </section>

    </>
  );
}

/** «Informar forma de pagamento» (NF-e). */
export function ChavePagamento({ f }: { f: NotaFormulario }) {
  const { modelo, devolucaoVinculada, pagOn, setPagOn } = f;
  return (
    <>
          {modelo === 55 && !devolucaoVinculada && (
            <div className="cfg-row" style={{ marginTop: 8 }}>
              <div>
                <b>Informar forma de pagamento</b>
                <small>Pagamentos da NF-e (obrigatório apenas na NFC-e).</small>
              </div>
              <Switch checked={pagOn} onChange={setPagOn} label="Informar forma de pagamento" />
            </div>
          )}
    </>
  );
}

export function SecaoTransporte({ f, comChavePagamento = true }: { f: NotaFormulario; comChavePagamento?: boolean }) {
  const { modelo, destino, transp, setTransp, retFed, setRetFed, recursos, transpNome, jaTransportadora, cnpjTransp, escolherTransportadora, limparTransportadora, erros, valorVolume } = f;
  return (
    <>
        <section className="fsec reveal">
          <header>
            <h2>Transporte</h2>
            <p>O responsável pelo frete define os demais campos; volumes e pesos vêm dos itens.</p>
          </header>
          <div className="type-pick" style={{ gridTemplateColumns: "repeat(auto-fill, minmax(170px, 1fr))" }} role="radiogroup" aria-label="Responsável pelo frete" {...radiosTeclado()}>
            {FRETES.map((fr) => (
              <button key={fr.v} type="button" role="radio" aria-checked={transp.modalidade === fr.v} onClick={() => setTransp({ ...transp, modalidade: fr.v as 0 })}>
                <b>{fr.t}</b>
                <small>{fr.s}</small>
              </button>
            ))}
          </div>
          {transp.modalidade !== 9 && (
            <>
              <div className="addrow">
                <BuscaSelect<{ id: string; nome: string; documento?: string }>
                  label="Buscar transportadora"
                  placeholder="Transportadora: digite para buscar"
                  buscar={(q, sinal) => buscarTransportadoras(q, sinal).then((r) => r.map((p) => ({ id: p.id, nome: p.nome, documento: p.documento })))}
                  render={(p) => (
                    <>
                      {p.nome}
                      <small>{formatDoc(p.documento)}</small>
                    </>
                  )}
                  onPick={escolherTransportadora}
                />
                {transp.transportadora_id && (
                  <span className="muted">
                    {transpNome}{" "}
                    <button className="icon-btn" onClick={limparTransportadora} aria-label="Limpar transportadora">
                      <Trash className="ic sm" />
                    </button>
                  </span>
                )}
              </div>
              <div className="fgrid g4" style={{ marginTop: 10 }}>
                <Field como="div" label="CNPJ">
                  <Input kind="cpfcnpj" value={transp.documento} onChange={(ev) => (setTransp({ ...transp, documento: ev.target.value }), cnpjTransp.digitou(ev.target.value))} aria-label="CNPJ da transportadora" />
                  <CnpjStatus estado={cnpjTransp.estado(transp.documento ?? "")} onBuscarDeNovo={() => cnpjTransp.consultar(transp.documento ?? "")} />
                  {jaTransportadora && !transp.transportadora_id && <JaCadastrado papel="transportadora" nome={jaTransportadora.nome} onUsar={() => escolherTransportadora({ ...jaTransportadora, documento: docAlfa(transp.documento) })} />}
                </Field>
                <Field label="Razão social" span={2}>
                  <Input value={transp.nome} onChange={(ev) => setTransp({ ...transp, nome: ev.target.value })} aria-label="Razão social da transportadora" />
                </Field>
                <Field label="Inscrição estadual">
                  <Input value={transp.ie} onChange={(ev) => setTransp({ ...transp, ie: ev.target.value })} aria-label="IE da transportadora" />
                </Field>
                <Field label="Endereço" span={2}>
                  <Input value={transp.endereco} onChange={(ev) => setTransp({ ...transp, endereco: ev.target.value })} aria-label="Endereço da transportadora" />
                </Field>
                <Field label="Cidade">
                  <Input value={transp.cidade} onChange={(ev) => setTransp({ ...transp, cidade: ev.target.value })} aria-label="Cidade da transportadora" />
                </Field>
                <Field label="UF">
                  <Select value={transp.uf ?? ""} onChange={(ev) => setTransp({ ...transp, uf: ev.target.value })} placeholder="UF" options={UFS.map((u) => ({ value: u, label: u }))} aria-label="UF da transportadora" />
                </Field>
              </div>
              <h4 style={{ margin: "14px 0 0" }}>Volumes transportados</h4>
              <div className="fgrid g4">
                {(
                  [
                    ["quantidade", "Volumes"],
                    ["especie", "Espécie"],
                    ["marca", "Marca"],
                    ["numeracao", "Numeração"],
                    ["peso_liquido", "Peso líquido (kg)"],
                    ["peso_bruto", "Peso bruto (kg)"],
                  ] as const
                ).map(([k, rot]) => (
                  <Field key={k} label={rot} error={erros[`transporte.volume.${k}`]}>
                    <Input value={valorVolume(k)} onChange={(ev) => setTransp({ ...transp, volume: { ...transp.volume, [k]: ev.target.value } })} aria-label={rot} />
                  </Field>
                ))}
              </div>
            </>
          )}
          {modelo === 55 && transp.modalidade !== 9 && recursos.data?.transporte_retencoes && <VeiculoERetencaoICMS transp={transp} onChange={setTransp} destino={destino} erros={erros} />}
          {modelo === 55 && recursos.data?.transporte_retencoes && <RetencoesFederaisCampos valor={retFed} onChange={setRetFed} erros={erros} />}
          {recursos.data && !recursos.data.transporte_retencoes && temVeiculoOuRetencao(transp, retFed) && <AvisoRecursoDesligado onRemover={() => (setTransp(semVeiculoNemRetencao(transp)), setRetFed(undefined))} />}
          {comChavePagamento && <ChavePagamento f={f} />}
        </section>

    </>
  );
}

export function SecaoPagamento({ f }: { f: NotaFormulario }) {
  const { formas, vincula, transacoes, pagOn, pags, setPags, idsPags, t, somaPag, e } = f;
  return (
    <>
        {pagOn && (
          <section className="fsec reveal">
            <header>
              <h2>Pagamento da nota</h2>
              <p>Forma, valor e troco de cada pagamento da nota.</p>
            </header>
            {pags.map((p, i) => (
              <div className="fis-pag" key={idsPags.chave(i)}>
                <Field label="Forma de pagamento" req error={e(`pagamentos[${i}].meio`)}>
                  <Select value={p.forma_id} onChange={(ev) => setPags(pags.map((x, k) => (k === i ? { ...x, forma_id: ev.target.value } : x)))} placeholder="Selecione" options={(formas.data ?? []).map((f) => ({ value: f.id, label: f.nome }))} aria-label={`Forma do pagamento ${i + 1}`} />
                </Field>
                <Field label="Valor (R$)" req error={e(`pagamentos[${i}].valor`)}>
                  <Input kind="decimal" className="num" inputMode="decimal" value={p.valor} onChange={(ev) => setPags(pags.map((x, k) => (k === i ? { ...x, valor: ev.target.value } : x)))} aria-label={`Valor do pagamento ${i + 1}`} />
                </Field>
                <Field label="Vencimento" error={e(`pagamentos[${i}].vencimento`)}>
                  <Input type="date" value={p.vencimento ?? ""} onChange={(ev) => setPags(pags.map((x, k) => k === i ? { ...x, vencimento: ev.target.value } : x))} aria-label={`Vencimento do pagamento ${i + 1}`} />
                </Field>
                <Field label="Troco (R$)">
                  <Input kind="decimal" className="num" inputMode="decimal" value={p.troco} onChange={(ev) => setPags(pags.map((x, k) => (k === i ? { ...x, troco: ev.target.value } : x)))} aria-label={`Troco do pagamento ${i + 1}`} />
                </Field>
                <Field label="Código de autorização">
                  <Input value={p.autorizacao} onChange={(ev) => setPags(pags.map((x, k) => (k === i ? { ...x, autorizacao: ev.target.value } : x)))} aria-label={`Autorização do pagamento ${i + 1}`} />
                </Field>
                {vincula && (
                  <Field label="Transação vinculada" hint="Opcional: Pix, boleto ou TED iniciado antes da nota" error={e(`pagamentos[${i}].transacao_id`)}>
                    <Select
                      value={p.transacao_id ?? ""}
                      onChange={(ev) => setPags(pags.map((x, k) => (k === i ? { ...x, transacao_id: ev.target.value || undefined } : x)))}
                      placeholder="Sem vínculo"
                      options={(transacoes.data?.items ?? [])
                        .filter((x) => x.em_notas === 0 || x.id === p.transacao_id)
                        .map((x) => ({ value: x.id, label: `${x.id_transacao} · ${x.meio_nome}${x.valor ? ` · ${brl(x.valor)}` : ""}` }))}
                      aria-label={`Transação vinculada do pagamento ${i + 1}`}
                      aria-invalid={!!e(`pagamentos[${i}].transacao_id`)}
                    />
                    <ErroOpcoes q={transacoes} oque="as transações de pagamento" />
                  </Field>
                )}
                <button className="icon-btn" onClick={() => setPags(idsPags.remover(pags, i))} aria-label={`Remover pagamento ${i + 1}`}>
                  <Trash className="ic" />
                </button>
              </div>
            ))}
            <div className="addrow">
              <button className="btn ghost" onClick={() => setPags([...pags, { forma_id: formas.data?.[0]?.id ?? "", valor: t ? t.total : "", troco: "", autorizacao: "" }])} data-testid="add-pagamento">
                <Plus className="ic" />
                Adicionar pagamento
              </button>
              {t && pags.length > 0 && Math.abs(somaPag - num(t.total)) > 0.005 && <span className="muted">A soma dos pagamentos ({brl(somaPag)}) difere do total ({brl(t.total)}).</span>}
            </div>
          </section>
        )}

    </>
  );
}

export function SecaoTotais({ f }: { f: NotaFormulario }) {
  const { M, devolucaoVinculada, naturezaId, setAjustando, linhas, calc, t } = f;
  return (
    <>
        <section className="fsec reveal">
          <header>
            <h2>Confira os totais da nota</h2>
            <p>Calculados pelos itens, no servidor.</p>
          </header>
          <div className="fis-total">
            <div>
              <small>Total da {M.nome}</small>
              <b data-testid="total-nota">{brl(t?.total ?? 0)}</b>
            </div>
            <small>Tributos aproximados: {brl(t?.tributos ?? 0)}</small>
            {!devolucaoVinculada && (
              <button type="button" className="btn" onClick={() => setAjustando(true)} disabled={!naturezaId || linhas.length === 0} data-testid="ajustar-total">
                <SlidersHorizontal className="ic" />
                Ajustar total
              </button>
            )}
          </div>
          <div className="fis-resumo">
            {(
              [
                ["Total bruto dos produtos", t?.produtos],
                // Os valores da nota inteira só aparecem quando há algum
                ...([["Frete", t?.frete], ["Seguro", t?.seguro], ["Desconto", t?.desconto], ["Outras despesas", t?.outras]] as const).filter(([, v]) => num(v ?? "0") !== 0),
                ["Base de cálculo do ICMS", t?.base_icms],
                ["Total do ICMS", t?.icms],
                ["Total de IPI", t?.ipi],
                ["Total de PIS", t?.pis],
                ["Total de COFINS", t?.cofins],
              ] as [string, string | undefined][]
            ).map(([k, v]) => (
              <div key={k}>
                <small>{k}</small>
                <b>{brl(v ?? 0)}</b>
              </div>
            ))}
          </div>
          {calc && calc.avisos.length > 0 && (
            <div className="note warn fis-aviso" style={{ marginTop: 12 }}>
              <b>Atenção antes de emitir</b>
              <ul>
                {calc.avisos.slice(0, 8).map((a, i) => (
                  <li key={i}>{a}</li>
                ))}
              </ul>
            </div>
          )}
        </section>

    </>
  );
}

export function SecaoInformacoes({ f }: { f: NotaFormulario }) {
  const { info, setInfo, infoFisco, setInfoFisco, calc } = f;
  return (
    <>
        <section className="fsec reveal">
          <header>
            <h2>Informações adicionais da nota</h2>
            <p>Textos impressos no DANFE e enviados à Sefaz junto com a nota.</p>
          </header>
          <Field label="Informações complementares" hint="O valor aproximado dos tributos é acrescentado automaticamente.">
            <textarea rows={3} style={{ width: "100%" }} value={info ?? calc?.info_complementar ?? ""} onChange={(ev) => setInfo(ev.target.value)} aria-label="Informações complementares" />
          </Field>
          <Field label="Informações de interesse do fisco">
            <textarea rows={2} style={{ width: "100%" }} value={infoFisco} onChange={(ev) => setInfoFisco(ev.target.value)} aria-label="Informações de interesse do fisco" />
          </Field>
        </section>
    </>
  );
}

/** Tributação de um item. */
export function JanelaTributacao({ f, comErros }: { f: NotaFormulario; comErros?: boolean }) {
  const { gruposTrib, tipoOp, setEditando, calc, setL, itemEdit, linhaEdit, calcEdit, e } = f;
  const erroDe = (campo: string) => (comErros ? e(`itens[${itemEdit}].${campo}`) : undefined);
  return (
    <>
      <Modal
        open={!!linhaEdit}
        onClose={() => setEditando(null)}
        title={linhaEdit ? `Tributação do item ${itemEdit + 1}` : ""}
        wide
        footer={
          <button className="btn primary" onClick={() => setEditando(null)}>
            Concluir
          </button>
        }
      >
        {linhaEdit && (
          <>
            <p className="muted" style={{ marginTop: 0 }}>
              {linhaEdit.descricao || "Item sem descrição"}
            </p>
            <div className="fis-modal-grid">
              <Field label="Grupo de tributação" hint={calcEdit?.grupo_nome ? `Aplicado: ${calcEdit.grupo_nome}` : undefined}>
                <Select value={linhaEdit.grupo_id ?? ""} onChange={(ev) => setL(linhaEdit.key, { grupo_id: ev.target.value || null })} placeholder="Padrão da natureza ou do produto" options={(gruposTrib.data ?? []).map((g) => ({ value: g.id, label: g.nome }))} aria-label="Grupo de tributação do item" />
                <ErroApoio consultas={[[gruposTrib, OQUE.gruposTrib]]} />
              </Field>
              <Field label="CFOP" hint={`Calculado: ${calcEdit?.cfop ?? "—"}`} error={erroDe("cfop")} como="div">
                <CampoCFOP titulo="Buscar o código fiscal do item na tabela" direcao={tipoOp === "0" ? "entrada" : "saida"} onEscolher={(cfop) => setL(linhaEdit.key, { cfop })}>
                  <Input value={linhaEdit.cfop} onChange={(ev) => setL(linhaEdit.key, { cfop: digits(ev.target.value).slice(0, 4) })} aria-label="CFOP do item" />
                </CampoCFOP>
              </Field>
              <Field label="NCM" error={erroDe("ncm")}>
                <Input value={linhaEdit.ncm} onChange={(ev) => setL(linhaEdit.key, { ncm: digits(ev.target.value).slice(0, 8) })} aria-label="NCM do item" />
              </Field>
              <Field label="CEST" como="div" error={erroDe("cest")}>
                <CampoCEST ncm={linhaEdit.ncm} onEscolher={(cest) => setL(linhaEdit.key, { cest })}>
                  <Input value={linhaEdit.cest} onChange={(ev) => setL(linhaEdit.key, { cest: digits(ev.target.value).slice(0, 7) })} aria-label="CEST do item" />
                </CampoCEST>
              </Field>
              <Field label="Unidade">
                <Input value={linhaEdit.unidade} onChange={(ev) => setL(linhaEdit.key, { unidade: ev.target.value.toUpperCase() })} aria-label="Unidade do item" />
              </Field>
              {calc?.exige_atividade_sn && (
                <Field
                  label="Atividade do Simples"
                  hint={
                    linhaEdit.atividade_sn
                      ? "Selecionada apenas para este item."
                      : calcEdit?.atividade_sn_sugerida
                        ? "Sugerida: 90 (devolução, transferência, remessa ou bonificação)."
                        : `Na nota: ${ATIVIDADES_SN.find((a) => a.value && a.value === calcEdit?.atividade_sn_nota)?.label ?? "não informada"}.`
                  }
                >
                  <Select
                    value={linhaEdit.atividade_sn}
                    onChange={(ev) => setL(linhaEdit.key, { atividade_sn: ev.target.value })}
                    placeholder="Automática"
                    options={ATIVIDADES_SN.filter((a) => a.value)}
                    aria-label="Atividade do Simples do item"
                  />
                </Field>
              )}
              <Field label="Origem">
                <Select value={linhaEdit.origem} onChange={(ev) => setL(linhaEdit.key, { origem: ev.target.value })} placeholder="Do grupo ou do produto" options={ORIGENS.map((o, i) => ({ value: String(i), label: o }))} aria-label="Origem do item" />
              </Field>
              {(["desconto", "frete", "seguro", "outras"] as const).map((k) => (
                <Field key={k} label={{ desconto: "Desconto (R$)", frete: "Frete (R$)", seguro: "Seguro (R$)", outras: "Outras despesas (R$)" }[k]} error={erroDe(k)}>
                  <Input kind="decimal" className="num" inputMode="decimal" value={linhaEdit[k]} onChange={(ev) => setL(linhaEdit.key, { [k]: ev.target.value })} aria-label={k} />
                </Field>
              ))}
            </div>
            {calcEdit && (
              <table aria-label="Tributos do item" className="fis-imp" style={{ width: "100%", marginTop: 14 }}>
                <thead>
                  <tr>
                    <th align="left">Imposto</th>
                    <th align="left">Situação</th>
                    <th align="right">Base</th>
                    <th align="right">Alíquota</th>
                    <th align="right">Valor</th>
                  </tr>
                </thead>
                <tbody>
                  <tr>
                    <td>ICMS</td>
                    <td>{calcEdit.impostos.icms.situacao || "—"}</td>
                    <td align="right">{brl(calcEdit.impostos.icms.base)}</td>
                    <td align="right">{calcEdit.impostos.icms.aliquota}%</td>
                    <td align="right">{brl(calcEdit.impostos.icms.valor)}</td>
                  </tr>
                  {num(calcEdit.impostos.icms.valor_st) > 0 && (
                    <tr>
                      <td>ICMS ST</td>
                      <td />
                      <td align="right">{brl(calcEdit.impostos.icms.base_st)}</td>
                      <td align="right">{calcEdit.impostos.icms.aliquota_st}%</td>
                      <td align="right">{brl(calcEdit.impostos.icms.valor_st)}</td>
                    </tr>
                  )}
                  {calcEdit.impostos.ipi && (
                    <tr>
                      <td>IPI</td>
                      <td>{calcEdit.impostos.ipi.situacao}</td>
                      <td align="right">{brl(calcEdit.impostos.ipi.base)}</td>
                      <td align="right">{calcEdit.impostos.ipi.aliquota}%</td>
                      <td align="right">{brl(calcEdit.impostos.ipi.valor)}</td>
                    </tr>
                  )}
                  {(["pis", "cofins"] as const).map((k) => (
                    <tr key={k}>
                      <td>{k.toUpperCase()}</td>
                      <td>{calcEdit.impostos[k].situacao}</td>
                      <td align="right">{brl(calcEdit.impostos[k].base)}</td>
                      <td align="right">{calcEdit.impostos[k].aliquota}%</td>
                      <td align="right">{brl(calcEdit.impostos[k].valor)}</td>
                    </tr>
                  ))}
                  <tr>
                    <td>IBS/CBS</td>
                    <td>{calcEdit.impostos.ibscbs.situacao}</td>
                    <td align="right">{brl(calcEdit.impostos.ibscbs.base)}</td>
                    <td align="right">—</td>
                    <td align="right">{calcEdit.impostos.ibscbs.informativo ? "sem efeito no Simples" : brl(num(calcEdit.impostos.ibscbs.valor_cbs) + num(calcEdit.impostos.ibscbs.valor_ibs_uf) + num(calcEdit.impostos.ibscbs.valor_ibs_mun))}</td>
                  </tr>
                </tbody>
              </table>
            )}
            {calcEdit?.impostos.avisos.map((a, i) => (
              <div className="note warn" key={i} style={{ marginTop: 8 }}>
                {a}
              </div>
            ))}
          </>
        )}
      </Modal>
    </>
  );
}

