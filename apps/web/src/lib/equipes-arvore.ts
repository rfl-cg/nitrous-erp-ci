// PERM-04: a árvore de equipes montada a partir da lista plana da API (pai_id). Funções puras, sem React.

export type NoEquipe = { id: string; nome: string; pai_id?: string | null };

export type LinhaArvore<T extends NoEquipe> = { equipe: T; nivel: number; temFilhas: boolean };

/** Filhas de cada equipe (chave `""` = primeiro nível), na ordem em que a lista veio (a API já ordena por nome). */
export function filhasPorPai<T extends NoEquipe>(lista: readonly T[]): Map<string, T[]> {
  const ids = new Set(lista.map((e) => e.id));
  const m = new Map<string, T[]>();
  for (const e of lista) {
    // pai que não está na lista (não deveria existir) vira primeiro nível, para a equipe nunca sumir da tela
    const chave = e.pai_id && ids.has(e.pai_id) ? e.pai_id : "";
    m.set(chave, [...(m.get(chave) ?? []), e]);
  }
  return m;
}

/** As linhas visíveis da árvore, em profundidade; `fechadas` são as equipes recolhidas (as filhas delas não aparecem). */
export function linhasDaArvore<T extends NoEquipe>(lista: readonly T[], fechadas: ReadonlySet<string>): LinhaArvore<T>[] {
  const filhas = filhasPorPai(lista);
  const out: LinhaArvore<T>[] = [];
  const visitadas = new Set<string>();
  const descer = (pai: string, nivel: number) => {
    for (const e of filhas.get(pai) ?? []) {
      if (visitadas.has(e.id)) continue; // defesa contra um ciclo que o servidor nunca deixa gravar
      visitadas.add(e.id);
      const sub = filhas.get(e.id) ?? [];
      out.push({ equipe: e, nivel, temFilhas: sub.length > 0 });
      if (!fechadas.has(e.id)) descer(e.id, nivel + 1);
    }
  };
  descer("", 0);
  return out;
}

/** Ids da equipe e de todas as de baixo (nada disso pode ser o novo pai dela). */
export function idsDaSubarvore(lista: readonly NoEquipe[], id: string): Set<string> {
  const filhas = filhasPorPai(lista);
  const out = new Set<string>([id]);
  const fila = [id];
  while (fila.length) {
    for (const f of filhas.get(fila.pop() as string) ?? []) {
      if (!out.has(f.id)) {
        out.add(f.id);
        fila.push(f.id);
      }
    }
  }
  return out;
}

/** Para onde `id` pode ir: toda equipe que não é ela nem descendente dela, com o nível (para recuar o nome na lista). */
export function destinosValidos<T extends NoEquipe>(lista: readonly T[], id: string): { equipe: T; nivel: number }[] {
  const fora = idsDaSubarvore(lista, id);
  return linhasDaArvore(lista, new Set())
    .filter((l) => !fora.has(l.equipe.id))
    .map((l) => ({ equipe: l.equipe, nivel: l.nivel }));
}

/** Soltar `id` sobre `alvo` (ou sobre o primeiro nível, `alvo = null`) muda alguma coisa e não faz ciclo? */
export function podeMoverPara(lista: readonly NoEquipe[], id: string, alvo: string | null): boolean {
  const eq = lista.find((e) => e.id === id);
  if (!eq) return false;
  if ((eq.pai_id ?? null) === alvo) return false;
  return alvo === null || !idsDaSubarvore(lista, id).has(alvo);
}
