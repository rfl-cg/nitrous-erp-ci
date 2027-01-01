import { useState } from "react";
import { get } from "../api";
import { dataHora } from "../format";
import type { Auditoria } from "../tipos";
import { Card, Estado, useCarga } from "../ui";

const ROTULO: Record<string, string> = {
  "console.entrada": "Entrada no console", "empresa.estender_teste": "Teste estendido", "empresa.mudar_plano": "Plano alterado", "empresa.suspender": "Empresa suspensa",
  "empresa.reativar": "Empresa reativada", "empresa.reenviar_convite": "Convite reenviado", "config.vencimentos": "Vencimentos informados",
  "status.publicar": "Página de status publicada", "status.despublicar": "Página de status retirada", "status.incidente_criar": "Incidente publicado", "status.incidente_atualizar": "Incidente atualizado", "status.incidente_apagar": "Incidente excluído",
  "config.custos": "Custos informados", "console.ler": "Tela aberta", "suporte.responder": "Chamado respondido", "suporte.resolver": "Chamado resolvido", "suporte.reabrir": "Chamado reaberto",
  "github.repetir_falha": "Partes com falha repetidas no GitHub",
  "ideia.criar": "Ideia registrada", "ideia.editar": "Ideia alterada", "ideia.mover": "Ideia movida de coluna", "ideia.aprovar": "Ideia aprovada",
  "aviso.criar": "Aviso publicado", "aviso.encerrar": "Aviso encerrado",
  "fila.reprocessar": "Fila reprocessada", "recurso.salvar": "Recurso em teste alterado", "config.resumo": "Resumo e alertas configurados", "resumo.enviar": "Resumo enviado agora",
  "lgpd.registrar": "Pedido de LGPD registrado", "lgpd.andamento": "Pedido de LGPD atualizado",
  "atualizacao.pedir": "Atualização pedida",
  "empresa.criar": "Empresa criada", "empresa.suporte_abrir": "Acesso de suporte aberto", "empresa.suporte_sair": "Acesso de suporte encerrado", "empresa.ativar": "Empresa ativada", "plano.salvar": "Plano salvo", "plano.duplicar": "Plano duplicado", "plano.arquivar": "Plano arquivado", "plano.reativar": "Plano reativado", "plano.excluir": "Plano excluído", "plano.realinhar": "Condições atuais aplicadas ao plano", "servico.salvar": "Serviço salvo", "liberacao.conceder": "Serviço liberado para a empresa", "liberacao.retirar": "Liberação de serviço retirada", "config.teste_dias": "Dias de teste alterados",
  "passkey.ligar": "Entrada com passkey ativada", "passkey.desligar": "Entrada com passkey desativada", "passkey.registrar": "Passkey registrada", "passkey.remover": "Passkey removida", "passkey.entrar": "Entrada com passkey", "passkey.contador_suspeito": "Passkey recusada: contador suspeito",
  "cupom.criar": "Cupom criado", "cupom.editar": "Cupom alterado", "cupom.pausar": "Cupom pausado", "cupom.reativar": "Cupom reativado", "cupom.encerrar": "Cupom encerrado", "cupom.prorrogar": "Validade de cupom prorrogada", "cupom.excluir": "Cupom excluído", "cupom.aplicar": "Cupom aplicado à empresa", "cupom.retirar_beneficio": "Benefício de cupom retirado",
  "passkey.revogar": "Passkey revogada", "passkey.entrada_recusada": "Entrada com passkey recusada",
};

export function AuditoriaTela() {
  const [pagina, setPagina] = useState(1);
  const c = useCarga(() => get<Auditoria>(`/plataforma/auditoria?pagina=${pagina}&por_pagina=50`), [pagina]);
  return (
    <section className="scr" aria-labelledby="h-aud">
      <div className="page-head"><div><div className="eyebrow">CD-00 · registro de todas as ações do console, sem exclusão nem edição</div><h1 id="h-aud">Registro de auditoria</h1></div></div>
      <Card plano>
        <Estado c={c} linhas={5}>{(a) => a.itens.length === 0 ? (
          <div style={{ padding: 16 }}><div className="empty"><b>Nenhum registro</b><p>As entradas no console e as ações sobre as empresas aparecem aqui.</p></div></div>
        ) : (
          <>
            <div className="tw stack"><table className="tbl-cards">
              <thead><tr><th>Data e hora</th><th>Usuário</th><th>Ação</th><th>Alvo</th><th>Motivo</th><th>IP</th></tr></thead>
              <tbody>{a.itens.map((r) => (
                <tr key={r.id}><td className="num">{dataHora(r.quando)}</td><td data-l="Usuário">{r.quem}</td><td data-l="Ação"><b>{ROTULO[r.acao] ?? r.acao}</b></td><td data-l="Alvo">{r.alvo || "—"}</td><td data-l="Motivo">{r.motivo || "—"}</td><td data-l="IP" className="mono x">{r.ip || "—"}</td></tr>
              ))}</tbody>
            </table></div>
            <div className="pager">
              <span className="grow num">Página {a.pagina} de {Math.max(1, Math.ceil(a.total / a.por_pagina))} · {a.total} registro(s)</span>
              <button className="btn sm" disabled={a.pagina <= 1} onClick={() => setPagina(a.pagina - 1)}>Anterior</button>
              <button className="btn sm" disabled={a.pagina * a.por_pagina >= a.total} onClick={() => setPagina(a.pagina + 1)}>Próxima</button>
            </div>
          </>
        )}</Estado>
      </Card>
    </section>
  );
}
