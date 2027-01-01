// «Pedidos» do vendedor no celular (CEL-06b, desenho `docs/modulos/celular-erp/pedidos.webp`): uma lista só, com os pedidos com envio
// pendente (guardados no aparelho) no alto e, abaixo, o que já está no sistema, por dia. Estado, regras e ações são os de
// `rascunhos-hooks`, os mesmos do computador e do tablet (`Rascunhos.tsx`); o aparelho, as chaves e a fila não mudam.
import { CheckCircle, Clock, ClipboardText, ClockCountdown, PaperPlaneTilt, PencilSimple, ShareNetwork, Warning, WarningCircle, type Icon } from "@phosphor-icons/react";
import { Link } from "@tanstack/react-router";
import { brl, horaBR } from "../../../lib/format";
import { diaISO, rotuloDia } from "../../../lib/datas";
import { useEstadoDaTela } from "../../../lib/estado-da-tela";
import { virgula } from "../../../lib/numeros";
import { EsqueletoLista } from "../../../ui/celular/Estados";
import { Linha, type Tom } from "../../../ui/celular/Linha";
import { BuscaCelular } from "../../../ui/celular/ListaCelular";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { Secao } from "../../../ui/celular/Secao";
import { Microfone } from "../../../ui/Microfone";
import { Empty, Spinner } from "../../../ui/ui";
import { assinaturaAlterada, assinaturaValida, hashDocumento } from "../assinatura";
import { AssinaturaSheet } from "../AssinaturaSheet";
import { palavrasDe } from "../busca";
import { FolhaAssinado } from "../Fecho";
import type { RascunhoCampo } from "../carrinho";
import { FILTROS_RASCUNHO, rotuloEstado, textoDias, totalDe, validade } from "../guardados";
import { pagamentoCurto } from "../passos";
import { usarPrecosNovos } from "../fila-campo";
import { AssinaturasARefazer, EnviosAConferir, FolhaRascunho, nItens, useNoSistema, usePedidosDoVendedor, type ItemSistema } from "../rascunhos-hooks";
import "../rascunhos.css";
import "./rascunhos-celular.css";

type Quais = "todos" | "pendentes" | "aprovacao";
type Pedidos = ReturnType<typeof usePedidosDoVendedor>;

const TOM: Record<ReturnType<typeof rotuloEstado>["tom"], { tom: Tom; icone: Icon }> = {
  ok: { tom: "sucesso", icone: CheckCircle },
  aviso: { tom: "aviso", icone: ClockCountdown },
  erro: { tom: "perigo", icone: WarningCircle },
  neutro: { tom: "neutro", icone: PencilSimple },
};

/** O dia do cliente aparece junto da hora só quando não é hoje. */
const quando = (iso: string) => {
  const dia = rotuloDia(diaISO(iso, null));
  return dia === "Hoje" ? horaBR(iso) : `${dia}, ${horaBR(iso)}`;
};

function Pendente({ r, p }: { r: RascunhoCampo; p: Pedidos }) {
  const e = rotuloEstado(r);
  const v = validade(r);
  const nome = r.cliente?.nome ?? "cliente não selecionado";
  const escolhendo = !!p.marcados;
  return (
    <Linha
      testid="campo-rascunho"
      dados={{ "data-estado": r.estado }}
      titulo={r.cliente?.nome ?? "Sem cliente"}
      rotulo={`${escolhendo ? "Selecionar" : "Abrir"} rascunho de ${nome}`}
      aoTocar={() => p.setAberto(r.id)}
      abreDialogo
      selecao={p.marcados ? { marcada: p.marcados.has(r.id) && r.estado === "pronto", desabilitada: r.estado !== "pronto", alternar: () => p.marcar(r.id) } : undefined}
      valor={brl(totalDe(r))}
      situacao={{ texto: e.texto, ...TOM[e.tom], testid: "campo-rascunho-estado" }}
      secundaria={
        <>
          <span>{nItens(r.linhas.length)}{v.aviso && !v.vencido ? ` · expira em até ${textoDias(v.dias ?? 0)}` : ""}</span>
          <span data-testid="campo-rascunho-pagamento">{pagamentoCurto(r.pagamento)} · <span className="num">{quando(r.mexido_em)}</span></span>
          {assinaturaValida(r) && <span className="ok" data-testid="campo-rascunho-assinado">Assinado{r.assinatura?.lat != null ? " · localização registrada" : ""}</span>}
          {assinaturaAlterada(r) && <span className="aviso" data-testid="campo-rascunho-alterado">Documento alterado: assinar novamente</span>}
          {r.estado === "precisa_revisao" && r.erros?.length ? <span className="erro">{r.erros.length === 1 ? r.erros[0] : `${r.erros.length} pontos para conferir`}</span> : null}
        </>
      }
      acao={
        !escolhendo && r.estado === "pronto" ? (
          <button type="button" className="btn primary" disabled={!p.online} onClick={() => void p.enviar(r)} data-testid="campo-rascunho-enviar">
            {p.online ? "Enviar" : "Aguardando conexão"}
          </button>
        ) : undefined
      }
    />
  );
}

function NoSistema({ i, copiar }: { i: ItemSistema; copiar: () => void }) {
  const documento = i.documento === "venda" ? "Venda" : "Orçamento";
  return (
    <Linha
      testid="campo-no-sistema"
      titulo={i.cliente || `${documento} nº ${i.numero}`}
      valor={brl(i.total)}
      situacao={i.situacao ? { texto: i.situacao, tom: i.aviso || i.aguardando ? "aviso" : "neutro", icone: i.aguardando ? Clock : undefined } : undefined}
      secundaria={
        <>
          <span>{documento} nº {i.numero}</span>
          {i.aviso && <span className="aviso">{i.aviso}</span>}
        </>
      }
      // esperando aprovação ou sem ela não vai ao cliente, como no cartão «Pedido enviado»
      acao={
        i.semCopia ? undefined : (
          <button type="button" className="btn" aria-label={`Enviar cópia ${i.documento === "venda" ? "da venda" : "do orçamento"} ${i.numero} ao cliente`} onClick={copiar} data-testid="campo-copia-cliente">
            <ShareNetwork className="ic" aria-hidden="true" />
          </button>
        )
      }
    />
  );
}

export default function RascunhosCelular() {
  const p = usePedidosDoVendedor({ juntas: true });
  const [quais, setQuais] = useEstadoDaTela<Quais>("rasc:quais", "todos");
  const s = useNoSistema(p.funcionarioId && !p.noSistema.isError ? p.noSistema.data?.items : undefined, p.enviados);
  const buscandoSistema = !!p.funcionarioId && p.noSistema.isPending && p.online;
  const erroSistema = !!p.funcionarioId && p.noSistema.isError;
  const palavras = palavrasDe(p.busca);
  const casaNome = (nome: string) => palavras.every((palavra) => palavrasDe(nome).some((n) => n.startsWith(palavra)));
  const pendentes = quais === "aprovacao" ? [] : p.visiveis;
  const doSistema = quais === "pendentes" ? [] : s.lista.filter((i) => casaNome(i.cliente) && (quais !== "aprovacao" || i.aguardando));
  const dias = new Map<string, ItemSistema[]>();
  for (const i of doSistema) dias.set(i.data.slice(0, 10), [...(dias.get(i.data.slice(0, 10)) ?? []), i]);
  const nada = p.carregado && !buscandoSistema && !p.rascunhos.length && !s.lista.length && !s.conflitos.length && !s.aConferir.length;
  const filtrando = p.filtro !== "todos";

  return (
    <div className={`cel cp-pg cp-rasc cp-rasc-cel ${!p.online && p.fila.total > 0 ? "sem-sinal" : ""}`} data-testid="campo-rascunhos">
      {!nada && (
        <>
          <BuscaCelular rotulo="Buscar cliente" valor={p.busca} aoMudar={p.setBusca} ditado={<Microfone aoTexto={p.setBusca} />} aoFiltrar={p.rascunhos.length ? () => p.setVendoFiltros((v) => !v) : undefined} filtrosAtivos={filtrando ? 1 : 0} testidFiltrar="campo-rascunho-filtros" />
          {p.rascunhos.length > 0 && (p.vendoFiltros || filtrando) && <Pilulas rotulo="Filtros dos rascunhos" opcoes={FILTROS_RASCUNHO.map(([valor, rotulo]) => ({ valor, rotulo }))} valor={p.filtro} aoEscolher={p.setFiltro} />}
          <Pilulas<Quais>
            rotulo="Situação dos pedidos"
            valor={quais}
            aoEscolher={(q) => {
              setQuais(q);
              p.setMarcados(null);
            }}
            opcoes={[
              { valor: "todos", rotulo: "Todos" },
              { valor: "pendentes", rotulo: "Envio pendente", quantidade: p.rascunhos.length, testid: "campo-quais-pendentes" },
              { valor: "aprovacao", rotulo: "Em aprovação", quantidade: s.lista.filter((i) => i.aguardando).length },
            ]}
          />
        </>
      )}

      {p.oCartao}
      <EnviosAConferir aConferir={s.aConferir} />
      <AssinaturasARefazer conflitos={s.conflitos} onRefazer={(r) => void s.abrirRefazer(r)} />

      {p.emAndamento && (
        <Link to="/campo/pedido" className="cp-card" data-testid="campo-em-andamento">
          <b>Pedido em andamento</b>
          <span>{p.c.cliente ? `${p.c.cliente.nome} · ` : ""}{nItens(p.c.itens)} · {virgula(String(p.c.unidades))} un · <span className="num">{brl(p.c.totalFinal)}</span></span>
        </Link>
      )}

      {p.resumo.assinadosPendentes > 0 && (
        <p className="cp-rasc-alerta erro" data-testid="campo-aviso-assinados"><Warning className="ic" aria-hidden="true" />{p.resumo.assinadosPendentes === 1 ? "1 assinado e ainda não enviado" : `${p.resumo.assinadosPendentes} assinados e ainda não enviados`}</p>
      )}
      {p.resumo.somem && (
        <p className="cp-rasc-alerta" data-testid="campo-aviso-validade"><Warning className="ic" aria-hidden="true" />{p.resumo.somem.n === 1 ? "1 expira" : `${p.resumo.somem.n} expiram`} em até {textoDias(p.resumo.somem.dias)}</p>
      )}

      {!p.carregado ? (
        <div className="cp-centro"><Spinner /></div>
      ) : (
        pendentes.length > 0 && (
          <Secao titulo="Pedidos com envio pendente">
            {p.marcados ? (
              <div className="cp-rasc-lote cp-rasc-sel" data-testid="campo-selecao">
                <span><b>{p.selecao.length} {p.selecao.length === 1 ? "selecionado" : "selecionados"}</b> · <span className="num">{brl(p.selecao.reduce((t, r) => t + totalDe(r), 0))}</span></span>
                <button type="button" className="btn ghost" onClick={() => p.setMarcados(null)} data-testid="campo-selecionar">Cancelar</button>
                <button
                  type="button"
                  className="btn primary"
                  disabled={!p.selecao.length || p.enviando}
                  onClick={async () => {
                    if (p.online) await p.enviarVarios(p.selecao);
                    else if (!(await p.colocarNaFila(p.selecao))) return;
                    p.setMarcados(null);
                  }}
                  data-testid="campo-enviar-selecionados"
                >
                  {p.online ? <PaperPlaneTilt className="ic" aria-hidden="true" /> : <ClockCountdown className="ic" aria-hidden="true" />}
                  {p.online ? "Enviar" : "Colocar na fila"} {p.selecao.length > 0 && p.selecao.length} {p.selecao.length === 1 ? "selecionado" : "selecionados"}
                </button>
              </div>
            ) : (
              p.resumo.prontos.length > 0 && (
                <div className="cp-rasc-lote" data-testid="campo-resumo-prontos">
                  <span><b>{p.resumo.prontos.length} {p.resumo.prontos.length === 1 ? "pronto" : "prontos"}</b> · <span className="num">{brl(p.resumo.totalProntos)}</span></span>
                  <button type="button" className="btn ghost" onClick={() => p.setMarcados(new Set())} data-testid="campo-selecionar">Selecionar</button>
                  <button type="button" className="btn primary" disabled={!p.online || p.enviando} onClick={() => void p.enviarVarios(p.resumo.prontos)} data-testid="campo-enviar-prontos">
                    <PaperPlaneTilt className="ic" aria-hidden="true" />Enviar {p.resumo.prontos.length} {p.resumo.prontos.length === 1 ? "pronto" : "prontos"}
                  </button>
                  {!p.online && (
                    <button type="button" className="btn primary" onClick={() => void p.colocarNaFila(p.resumo.prontos)} data-testid="campo-fila-prontos">
                      <ClockCountdown className="ic" aria-hidden="true" />Colocar {p.resumo.prontos.length} na fila
                    </button>
                  )}
                </div>
              )
            )}
            <ul className="cel-cartao cel-lista" aria-label="Pedidos com envio pendente">
              {pendentes.map((r) => <Pendente key={r.id} r={r} p={p} />)}
            </ul>
          </Secao>
        )
      )}

      {[...dias].map(([dia, itens]) => (
        <Secao key={dia} titulo={rotuloDia(dia)}>
          <ul className="cel-cartao cel-lista" aria-label={`Pedidos no sistema: ${rotuloDia(dia)}`}>
            {itens.map((i) => <NoSistema key={i.id} i={i} copiar={() => s.mandarCopia(i.id, p.enviados.find((r) => r.pedido_id === i.id)?.cliente?.telefone, i.documento)} />)}
          </ul>
        </Secao>
      ))}

      {buscandoSistema && quais !== "pendentes" && <EsqueletoLista linhas={2} />}
      {erroSistema && <p className="cp-nota" role="status">Não foi possível consultar o sistema agora.</p>}
      {nada ? (
        <Empty icon={<ClipboardText className="ic" />} title="Nenhum pedido" text="Os pedidos salvos neste aparelho e os enviados ao sistema aparecem aqui." action={<Link className="btn primary" to="/campo">Abrir o catálogo</Link>} />
      ) : (
        p.carregado && !buscandoSistema && !pendentes.length && !doSistema.length && (
          <p className="cp-nota" data-testid="campo-rascunho-sem-resultado">Nenhum pedido com essa busca ou filtro.</p>
        )
      )}

      <FolhaRascunho
        r={p.sheet}
        online={p.online}
        onFila={async (r) => {
          if (await p.colocarNaFila([r])) p.setAberto(null);
        }}
        onPrecosNovos={async (r) => {
          if (!p.escopo) return;
          await usarPrecosNovos(p.escopo, r);
          p.toast("Preços atualizados no pedido");
        }}
        onFechar={() => p.setAberto(null)}
        onEnviar={async (r) => {
          const res = await p.enviar(r);
          if (res.tipo === "ok") p.setAberto(null);
        }}
        onContinuar={p.continuar}
        onDescartar={p.descartar}
      />
      <FolhaAssinado r={p.doAssinado} online={p.online} enviando={p.enviandoAssinado} onEnviar={p.enviarAssinado} onFechar={p.fecharAssinado} />
      <AssinaturaSheet aberto={!!s.refazer} onFechar={() => s.setRefazer(null)} cliente={s.refazer?.cliente ?? ""} total={s.refazer?.total ?? 0} hash={s.refazer ? hashDocumento(s.refazer.r) : ""} fotoAnterior={s.refazer && s.refazer.clienteId === s.refazer.r.cliente?.id ? s.refazer.r.assinatura?.foto : undefined} onConfirmar={s.gravarDeNovo} />
      {p.node}
    </div>
  );
}
