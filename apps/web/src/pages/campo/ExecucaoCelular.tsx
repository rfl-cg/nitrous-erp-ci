// CEL-07: visão de celular de «Em visita / Execução no ponto de venda» (`/campo/execucao/$clienteId`),
// seguindo o desenho `visita.webp` e os moldes de `ui/celular/` (CEL-02). Reaproveita `exec-hooks.tsx`, `exec-local.ts`
// (mesma fila offline), `useCliente360`, `useLevarAoPedido`, `CheckoutSheet` e `VisitaConcluidaSheet`.
// Carrega em chunk separado: computador e tablet não baixam este arquivo.
import { ArrowLeft, Camera, Check, CheckCircle, Info, ListChecks, NotePencil, Phone, ShoppingCartSimple, Tag, Trash, WifiSlash } from "@phosphor-icons/react";
import { Link, useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { useAgora } from "../../lib/agora";
import { dataCurta, fmtHora, haTempo } from "../../lib/datas";
import { brl, contagem } from "../../lib/format";
import { reduzMovimento } from "../../lib/midia";
import { numeroAte, qtd } from "../../lib/numeros";
import { useCan } from "../../lib/session";
import { ErroApoio } from "../../ui/ErroCarregar";
import { LinhaProduto } from "../../ui/LinhaProduto";
import { Button, Empty } from "../../ui/ui";
import { RodapeTarefa } from "../../ui/celular/Barra";
import { EsqueletoLista } from "../../ui/celular/Estados";
import { Linha } from "../../ui/celular/Linha";
import { Pilulas } from "../../ui/celular/Pilulas";
import { Secao } from "../../ui/celular/Secao";
import { useCheckinDaRota } from "./checkin-fluxo";
import { CheckoutSheet, type AlvoCheckout, type ResumoVisita } from "./Checkout";
import { Cliente360Sheet, useCliente360 } from "./Cliente360";
import { PerguntaExecucao, useExecucaoCampo } from "./exec-hooks";
import { MAX_FOTOS } from "./exec-local";
import { useLevarAoPedido } from "./repetir";
import { telefoneLink } from "./rota-local";
import { VisitaConcluidaSheet } from "./VisitaConcluida";
import "./crm-campo.css";
import "./crm-campo-f3.css";
import "./rota-celular.css";

function rolarPara(id: string) {
  document.getElementById(id)?.scrollIntoView({ behavior: reduzMovimento() ? "auto" : "smooth", block: "start" });
}

export default function ExecucaoCelular({ clienteId, visita, nomeUrl }: { clienteId: string; visita?: string; nomeUrl: string }) {
  const can = useCan();
  const nav = useNavigate();
  const ex = useExecucaoCampo(clienteId, visita, nomeUrl);
  const c360 = useCliente360(clienteId, ex.rota?.clientes_360);
  const levar = useLevarAoPedido();
  const { pedidoPara, folhas } = useCheckinDaRota(ex.e, ex.rota, ex.rotaCampo.dias);
  const [verCliente, setVerCliente] = useState(false);
  const [saida, setSaida] = useState<AlvoCheckout | null>(null);
  const [concluida, setConcluida] = useState<ResumoVisita | null>(null);

  const paradaAtual = ex.rotaCampo.hoje?.paradas.find((p) => p.cliente_id === clienteId);
  const visitaAtiva = visita || (paradaAtual?.em_andamento ? paradaAtual.visita_id : undefined) || undefined;
  const checkinEm = paradaAtual?.checkin_em;
  const agora = useAgora(30_000, !!visitaAtiva && !!checkinEm);
  const tempoVisita = checkinEm ? haTempo(checkinEm, { agora: new Date(agora) }) : "";

  if (ex.isLoading && !ex.rota) {
    return <div className="cel cel-vis"><EsqueletoLista /></div>;
  }

  // Sem campanha e sem visita ativa: mostra o estado vazio original
  if ((!ex.camp || !ex.r) && !visitaAtiva) {
    return (
      <div className="cel cel-vis">
        <Empty
          icon={<Info className="ic lg" />}
          title={ex.rota ? "Nenhuma campanha de execução vigente" : "Rota ainda não baixada"}
          text={ex.rota ? "O supervisor ainda não elaborou o checklist e a pesquisa para esta visita (Vendas › CRM de campo › Execução no ponto de venda do cliente)." : "Abra a rota uma vez com conexão: a campanha fica salva neste aparelho."}
          action={<Link className="btn cel-bt" to="/campo/rota">Voltar para a rota</Link>}
        />
      </div>
    );
  }

  const cliente = c360.data;
  const telefone = cliente?.telefone || paradaAtual?.telefone;
  const fotosCount = ex.r?.fotos.length ?? 0;
  const respPesquisa = ex.r ? ex.perguntas.filter((p) => ex.r!.respostas[p.id]?.valor_num || ex.r!.respostas[p.id]?.valor_texto).length : 0;
  const podeVender = can("vendas.orcamentos.criar|vendas.vendas.criar");
  const temCampanha = !!(ex.camp && ex.r);
  const temPesquisa = temCampanha && ex.perguntas.length > 0;
  const encerrarVisita = () => visitaAtiva && setSaida({ visita_id: visitaAtiva, cliente_id: clienteId, nome: ex.nome, checkin_em: checkinEm, frequencia: paradaAtual?.frequencia });

  return (
    <div className="cel cel-vis" data-testid="campo-execucao">
      <div className="cel-vis-cab">
        <Link to="/campo/rota" className="cel-topo-bt" aria-label="Voltar para a rota">
          <ArrowLeft aria-hidden="true" />
        </Link>
        <div className="cel-vis-cab-tx">
          <strong>{ex.nome}</strong>
          <small>
            {visitaAtiva
              ? tempoVisita
                ? `Em visita ${tempoVisita}`
                : "Visita em andamento"
              : "Execução no ponto de venda"}
          </small>
        </div>
        {telefone && (
          <a className="cel-topo-bt" href={telefoneLink(telefone)} aria-label={`Ligar para ${ex.nome}`}>
            <Phone aria-hidden="true" />
          </a>
        )}
      </div>

      {!ex.rede.online && (
        <p className="cp-nota rt-off" role="status">
          <WifiSlash className="ic" aria-hidden="true" /> Sem conexão. O preenchimento fica salvo neste aparelho e é enviado automaticamente após a reconexão.
        </p>
      )}

      <ErroApoio consultas={[[c360, "os dados do cliente"]]} />

      {ex.camps.length > 1 && ex.camp && (
        <Pilulas
          rotulo="Campanha"
          opcoes={ex.camps.map((x) => ({ valor: x.id, rotulo: x.nome }))}
          valor={ex.camp.id}
          aoEscolher={ex.setCampId}
        />
      )}

      {/* Cartão resumo «Nesta visita» (desenho visita.webp) */}
      <ul className="cel-cartao" aria-label="Tarefas nesta visita">
        {temCampanha && (
          <Linha
            inicio={fotosCount > 0 ? <CheckCircle className="cel-vis-ic ok" weight="fill" aria-hidden="true" /> : <Camera className="cel-vis-ic" aria-hidden="true" />}
            titulo="Foto da gôndola"
            situacao={fotosCount > 0 ? { texto: contagem(fotosCount, "foto", "fotos") } : undefined}
            aoTocar={() => rolarPara("visita-fotos")}
            seta
          />
        )}
        {temCampanha && ex.itensPres.length > 0 && (
          <Linha
            inicio={ex.c.respondidos >= ex.c.total && ex.c.total > 0 ? <CheckCircle className="cel-vis-ic ok" weight="fill" aria-hidden="true" /> : <ListChecks className="cel-vis-ic" aria-hidden="true" />}
            titulo="Checklist"
            situacao={{ texto: `${ex.c.respondidos} de ${ex.c.total}` }}
            aoTocar={() => rolarPara("visita-checklist")}
            seta
          />
        )}
        {temPesquisa || can("precos.concorrentes.ver") ? (
          <Linha
            inicio={respPesquisa > 0 && respPesquisa >= ex.perguntas.length ? <CheckCircle className="cel-vis-ic ok" weight="fill" aria-hidden="true" /> : <Tag className="cel-vis-ic" aria-hidden="true" />}
            titulo={temPesquisa ? "Pesquisa rápida" : "Preço do concorrente"}
            situacao={ex.perguntas.length > 0 && respPesquisa > 0 ? { texto: `${respPesquisa} de ${ex.perguntas.length}` } : undefined}
            aoTocar={() => (temPesquisa ? rolarPara("visita-pesquisa") : void nav({ to: "/campo/precos" }))}
            seta
          />
        ) : null}
        {temCampanha && (
          <Linha
            inicio={ex.r!.nota.trim() ? <CheckCircle className="cel-vis-ic ok" weight="fill" aria-hidden="true" /> : <NotePencil className="cel-vis-ic" aria-hidden="true" />}
            titulo="Anotação"
            situacao={ex.r!.nota.trim() ? { texto: "Preenchida" } : undefined}
            aoTocar={() => rolarPara("visita-anotacao")}
            seta
          />
        )}
      </ul>

      {temCampanha && ex.r && (
        <>
          <section id="visita-fotos" className="cel-cartao cel-vis-bloco">
            <div className="cel-vis-bloco-cab">
              <h2>Fotos da gôndola</h2>
              <span className="crm-dica num">{ex.r.fotos.length} de {MAX_FOTOS}</span>
            </div>
            <div className="ex-fotos" data-testid="ex-fotos">
              {ex.r.fotos.map((f) => (
                <div className="ex-foto" key={f.id} data-testid="ex-foto">
                  <img src={f.dataUrl} alt="Foto da gôndola" decoding="async" />
                  <span className="tag">{fmtHora(f.tirada_em)}{f.naFila ? " · na fila" : ""}</span>
                  {!f.naFila && (
                    <button type="button" className="rm" aria-label="Remover foto" onClick={() => ex.setR((a) => (a ? { ...a, fotos: a.fotos.filter((x) => x.id !== f.id) } : a))}>
                      <Trash className="ic" aria-hidden="true" />
                    </button>
                  )}
                </div>
              ))}
            </div>
            <input ref={ex.foto} type="file" accept="image/*" capture="environment" hidden onChange={(ev) => { void ex.tirar(ev.target.files?.[0]); ev.target.value = ""; }} data-testid="ex-foto-input" />
            <Button type="button" className="cel-bt largo" disabled={ex.r.fotos.length >= MAX_FOTOS} onClick={() => ex.foto.current?.click()} data-testid="ex-tirar-foto">
              <Camera className="ic" aria-hidden="true" />{ex.r.fotos.length ? "Tirar outra foto" : "Tirar foto da gôndola"}
            </Button>
            <p className="crm-dica ex-lgpd"><Info className="ic" aria-hidden="true" /> Fotografe só produtos e prateleiras. Não inclua pessoas (clientes, funcionários) nem documentos.</p>
          </section>

          {ex.itensPres.length > 0 && (
            <section id="visita-checklist" className="cel-cartao cel-vis-bloco" data-testid="ex-checklist">
              <div className="cel-vis-bloco-cab">
                <h2>Checklist de presença</h2>
                <span className="crm-dica num">{ex.c.respondidos} de {ex.c.total}</span>
              </div>
              {ex.itensPres.map((i) => <PerguntaExecucao key={i.id} i={i} r={ex.r!.respostas[i.id]} onMudar={(x) => ex.muda(i.id, x)} />)}
              {ex.c.ausentes > 0 && (
                <p className="ex-rup" role="status" data-testid="ex-ruptura">
                  {contagem(ex.c.ausentes, "item ausente", "itens ausentes")}: é exibido no painel do supervisor como ruptura.
                </p>
              )}
            </section>
          )}

          {ex.perguntas.length > 0 && (
            <section id="visita-pesquisa" className="cel-cartao cel-vis-bloco" data-testid="ex-pesquisa">
              <div className="cel-vis-bloco-cab">
                <h2>Pesquisa rápida</h2>
                <span className="crm-dica">{contagem(ex.perguntas.length, "pergunta", "perguntas")}</span>
              </div>
              {ex.perguntas.map((i) => <PerguntaExecucao key={i.id} i={i} r={ex.r!.respostas[i.id]} onMudar={(x) => ex.muda(i.id, x)} />)}
            </section>
          )}

          <section id="visita-anotacao" className="cel-cartao cel-vis-bloco">
            <label className="f">
              <span>Observação</span>
              <textarea className="in" rows={2} maxLength={500} value={ex.r.nota} onChange={(ev) => ex.setR({ ...ex.r!, nota: ev.target.value })} placeholder="Informação para o supervisor" />
            </label>
          </section>

          <div className="cel-vis-botoes">
            {ex.falta.length > 0 && (
              <p className="crm-dica" role="status" style={{ width: "100%" }}>
                Respostas pendentes: {ex.falta.map((i) => i.texto).join(", ")}{/[.?!]$/.test(ex.falta[ex.falta.length - 1]!.texto) ? "" : "."}
              </p>
            )}
            <Button type="button" className="cel-bt" onClick={() => void ex.salvar("rascunho")} disabled={ex.ocupado} data-testid="ex-rascunho">
              Salvar rascunho
            </Button>
            <Button type="button" className="cel-bt primary" onClick={() => void ex.salvar("concluida")} disabled={ex.ocupado || ex.falta.length > 0} data-testid="ex-concluir">
              <Check className="ic" aria-hidden="true" />Concluir execução
            </Button>
            {(ex.r.fotos.length > 0 || Object.keys(ex.r.respostas).length > 0) && (
              <button type="button" className="btn ghost" style={{ width: "100%" }} onClick={() => void ex.descartar()}>
                Descartar o que foi preenchido
              </button>
            )}
          </div>
        </>
      )}

      {/* Compras recorrentes (desenho visita.webp) */}
      {cliente && cliente.nao_levou.length > 0 && (
        <Secao titulo="Compras recorrentes">
          <ul className="cel-cartao lp-lista">
            {cliente.nao_levou.slice(0, 5).map((item) => {
              const media = qtd(item.qtd_media);
              return (
                <LinhaProduto
                  key={item.item_id}
                  foto={item.foto_id}
                  nome={<b>{item.nome}</b>}
                  colunas={[{ titulo: "Média por pedido", valor: media }]}
                  controle={
                    podeVender ? (
                      <button
                        type="button"
                        className="cel-vis-acao-link"
                        disabled={levar.ocupado}
                        onClick={() => void levar.por({ id: cliente.cliente_id, nome: cliente.nome }, item)}
                        aria-label={`Adicionar ${numeroAte(Number(item.quantidade) || Math.round(Number(item.qtd_media)) || 1, 3)} de ${item.nome}`}
                      >
                        Adicionar
                      </button>
                    ) : undefined
                  }
                />
              );
            })}
          </ul>
        </Secao>
      )}

      {/* Últimas compras (desenho visita.webp) */}
      {cliente && cliente.ultimas_compras.length > 0 && (
        <Secao titulo="Últimas compras" acao={{ rotulo: "Ver todas", aoTocar: () => setVerCliente(true) }}>
          <ul className="cel-cartao">
            {cliente.ultimas_compras.slice(0, 3).map((compra) => {
              const podeRepetir = podeVender && !!compra.linhas?.length;
              return (
                <li className="cel-linha" key={compra.pedido_id}>
                  <div className="cel-linha-alvo">
                    <span className="cel-linha-texto">
                      <span className="cel-linha-titulo">{dataCurta(compra.data)}</span>
                      <span className="cel-linha-sec">{contagem(compra.itens, "produto", "produtos")} · {brl(compra.total)}</span>
                    </span>
                    {podeRepetir ? (
                      <button
                        type="button"
                        className="cel-vis-acao-link"
                        disabled={levar.ocupado}
                        onClick={() => void levar.repetir({ id: cliente.cliente_id, nome: cliente.nome }, compra)}
                      >
                        Repetir pedido
                      </button>
                    ) : (
                      <span className="cel-linha-valor">{brl(compra.total)}</span>
                    )}
                  </div>
                </li>
              );
            })}
          </ul>
        </Secao>
      )}

      {/* sem permissão de venda só há uma ação: a secundária repetiria a principal */}
      {visitaAtiva && (
        <RodapeTarefa
          secundaria={podeVender ? { rotulo: "Encerrar visita", aoTocar: encerrarVisita } : undefined}
          acao={{
            rotulo: podeVender ? "Vender" : "Encerrar visita",
            icone: podeVender ? ShoppingCartSimple : Check,
            // a promessa segura o segundo toque enquanto a confirmação de troca de cliente está aberta
            rotuloCarregando: "Abrindo o pedido…",
            aoTocar: () => (podeVender ? pedidoPara({ cliente_id: clienteId, nome: ex.nome }) : void encerrarVisita()),
          }}
        />
      )}

      <Cliente360Sheet clienteId={verCliente ? clienteId : null} nome={ex.nome} baixados={ex.rota?.clientes_360} onFechar={() => setVerCliente(false)} />
      {folhas}
      <CheckoutSheet
        alvo={saida}
        escopo={ex.e}
        onFechar={() => setSaida(null)}
        onPedido={(a) => { setSaida(null); void pedidoPara(a); }}
        onConcluida={setConcluida}
      />
      <VisitaConcluidaSheet
        resumo={concluida}
        dia={ex.rotaCampo.hoje}
        onFechar={() => {
          setConcluida(null);
          void nav({ to: "/campo/rota" });
        }}
      />
    </div>
  );
}
