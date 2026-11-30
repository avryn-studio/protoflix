import { useEffect, useState } from "react";
import type { ReactNode } from "react";
import { Captions, Search, Trash2 } from "lucide-react";
import { api, ApiError } from "../../lib/api";
import { invalidate } from "../../api/store";
import { errorText } from "../../api/errors";
import { getLocale, t as i18n } from "../../i18n";
import { episodeDetail, titleResource } from "../../lib/library";
import type {
  ApiTrack,
  ApiVersion,
  ServerTitleDetail,
} from "../../lib/library";
import { useActiveModules } from "../../lib/catalog";
import { useServerSession } from "../../lib/serverSession";
import styles from "./TitlePage.module.css";

/*
 * Subtitles fetched through the subtitle module (ADR 0024, lot 8). They are kept by
 * the server, outside the library, and every viewer sees them: only those who may
 * bring content in may add or remove them.
 */

type Result = {
  id: string;
  language: string;
  release: string;
  downloads: number;
  hearing_impaired: boolean;
  hash_match: boolean;
  machine_made: boolean;
  saved?: boolean;
};

type Quota = { remaining: number; reset_at?: string };

// The renewal, in the viewer's own time.
function renewal(q: Quota) {
  if (!q.reset_at) return "";
  const d = new Date(q.reset_at);
  return Number.isNaN(d.getTime())
    ? ""
    : d.toLocaleTimeString(getLocale(), { hour: "2-digit", minute: "2-digit" });
}

// When spent downloads come back, from the wait the server gives.
function spentUntil(e: ApiError): Quota {
  return {
    remaining: 0,
    reset_at: e.retryAfter
      ? new Date(Date.now() + e.retryAfter * 1000).toISOString()
      : undefined,
  };
}

const languages = ["fr", "en", "es", "de", "it", "pt-pt", "pt-br", "nl", "ja"]; // i18n-ignore: language codes

function said(e: unknown) {
  if (e instanceof ApiError && e.code === "subtitles_quota")
    return i18n.title.subtitles.spent(renewal(spentUntil(e)));
  // The service's own words, passed on by the module.
  if (
    e instanceof ApiError &&
    (e.code === "subtitles_refused" || e.code === "subtitles_failed")
  )
    return e.message;
  const known: Record<string, string> = i18n.title.subtitles.errors;
  if (e instanceof ApiError && known[e.code]) return known[e.code];
  return errorText(e, "catalog");
}

// i18n-ignore: module id
const moduleID = "subtitles.opensubtitles";

/** Who may add subtitles: they add a track every viewer sees. */
function useMay() {
  const session = useServerSession();
  const me = session.state === "signed_in" ? session.me : null;
  return !!me && (me.role === "admin" || me.policy.downloads_allowed);
}

/** A film: its own subtitles. */
export function SubtitleFinder({ t }: { t: ServerTitleDetail }) {
  return (
    <Finder
      itemId={t.id}
      version={t.server.versions[0]}
      onChange={() => invalidate(titleResource)}
    />
  );
}

/** A series: the subtitles of the episode picked. */
export function EpisodeSubtitleFinder({ t }: { t: ServerTitleDetail }) {
  const tx = i18n.title.subtitles;
  const may = useMay();
  const active = useActiveModules();
  const keys = Object.keys(t.server.episodes).sort((a, b) => {
    const [sa, ea] = a.split("-").map(Number);
    const [sb, eb] = b.split("-").map(Number);
    return sa - sb || ea - eb;
  });
  const [picked, setPicked] = useState(keys[0] ?? "");
  // The version read, with the episode it belongs to: another episode picked
  // shows none until its own arrives.
  const [loaded, setLoaded] = useState<{ id: string; version?: ApiVersion }>({
    id: "",
  });
  const [round, setRound] = useState(0);
  const episodeId = t.server.episodes[picked];
  const version = loaded.id === episodeId ? loaded.version : undefined;
  const wanted = may && !!episodeId;
  useEffect(() => {
    if (!wanted) return;
    const run = { live: true };
    episodeDetail(episodeId)
      .then((d) => {
        if (run.live)
          setLoaded({ id: episodeId, version: d.editions?.[0]?.versions?.[0] });
      })
      .catch(() => {});
    return () => {
      run.live = false;
    };
  }, [wanted, episodeId, round]);
  // Without the module, the episodes' saved subtitles are not looked for: it
  // would mean reading every episode. They stay, and come back with it.
  if (!wanted || keys.length === 0 || !active.has(moduleID)) return null;
  const name = (k: string) => {
    const [s, e] = k.split("-").map(Number);
    const ep = t.seasons
      ?.find((x) => x.n === s)
      ?.episodes.find((x) => x.n === e);
    return tx.episode(s, e, ep?.title ?? "");
  };
  const picker = (
    <label className={styles.subsPick}>
      <span>{tx.pickEpisode}</span>
      <select value={picked} onChange={(e) => setPicked(e.target.value)}>
        {keys.map((k) => (
          <option key={k} value={k}>
            {name(k)}
          </option>
        ))}
      </select>
    </label>
  );
  return (
    <Finder
      key={episodeId}
      itemId={episodeId}
      version={version}
      picker={picker}
      onChange={() => setRound((n) => n + 1)}
    />
  );
}

function Finder({
  itemId,
  version,
  picker,
  onChange,
}: {
  itemId: string;
  version: ApiVersion | undefined;
  picker?: ReactNode;
  onChange: () => void;
}) {
  const tx = i18n.title.subtitles;
  const may = useMay();
  const active = useActiveModules();
  const [lang, setLang] = useState<string[]>(() => [
    getLocale().startsWith("en") ? "en" : "fr",
  ]);
  const [results, setResults] = useState<Result[] | null>(null);
  const [credit, setCredit] = useState("");
  const [quota, setQuota] = useState<Quota | null>(null);
  const [busy, setBusy] = useState("");
  const [error, setError] = useState("");
  const [added, setAdded] = useState<string[]>([]);

  const saved = (version?.subtitles ?? []).filter(
    (s: ApiTrack & { saved?: boolean }) => s.saved,
  );
  const searching = active.has(moduleID);
  // Without the module, what was saved can still be removed.
  if (!may || (!picker && (!version || (!searching && saved.length === 0))))
    return null;
  const base = `/api/v1/items/${encodeURIComponent(itemId)}/subtitles`;

  const run = async (what: string, fn: () => Promise<void>) => {
    setBusy(what);
    setError("");
    try {
      await fn();
    } catch (e) {
      setError(said(e));
      if (e instanceof ApiError && e.code === "subtitles_quota")
        setQuota(spentUntil(e));
    } finally {
      setBusy("");
    }
  };
  const search = () =>
    run("search", async () => {
      const a = await api<{
        results: Result[];
        credit?: string;
        quota?: Quota;
      }>(`${base}/search`, {
        method: "POST",
        body: { version_id: version?.id, languages: lang },
      });
      setResults(a.results);
      setCredit(a.credit ?? "");
      if (a.quota) setQuota(a.quota);
    });
  const add = (r: Result) =>
    run(r.id, async () => {
      const out = await api<{ quota?: Quota }>(base, {
        method: "POST",
        body: {
          version_id: version?.id,
          result_id: r.id,
          language: r.language,
          hearing_impaired: r.hearing_impaired,
        },
      });
      setAdded((a) => [...a, r.id]);
      if (out?.quota) setQuota(out.quota);
      onChange();
    });
  const remove = (track: ApiTrack) =>
    run(track.id, async () => {
      await api(
        `${base}/${encodeURIComponent(track.id)}?version_id=${encodeURIComponent(version?.id ?? "")}`,
        { method: "DELETE" },
      );
      onChange();
    });

  return (
    <section className={styles.section} aria-labelledby="subs-title">
      <header className={styles.sectionHead}>
        <h2 id="subs-title">{tx.title}</h2>
        <span className={styles.sectionNote}>{tx.note}</span>
      </header>
      {picker}
      {saved.length > 0 && (
        <ul className={styles.subsSaved}>
          {saved.map((s) => (
            <li key={s.id}>
              <Captions size={16} aria-hidden="true" />
              <span>
                {tx.language(s.language ?? "")}
                {s.hearing_impaired ? ` · ${tx.sdh}` : ""}
              </span>
              <button
                type="button"
                className={styles.subsButton}
                disabled={busy !== ""}
                onClick={() => remove(s)}
                aria-label={tx.remove}
              >
                <Trash2 size={15} aria-hidden="true" /> {tx.remove}
              </button>
            </li>
          ))}
        </ul>
      )}
      {searching && (
        <div className={styles.subsForm}>
          <fieldset className={styles.subsLangs}>
            <legend>{tx.languages}</legend>
            {languages.map((l) => (
              <label key={l}>
                <input
                  type="checkbox"
                  checked={lang.includes(l)}
                  onChange={(e) =>
                    setLang((cur) =>
                      e.target.checked
                        ? [...cur, l].slice(-5)
                        : cur.filter((x) => x !== l),
                    )
                  }
                />
                {tx.language(l)}
              </label>
            ))}
          </fieldset>
          <button
            type="button"
            className={styles.subsButton}
            disabled={busy !== "" || lang.length === 0 || !version}
            onClick={search}
          >
            <Search size={15} aria-hidden="true" />{" "}
            {busy === "search" ? tx.searching : tx.search}
          </button>
        </div>
      )}
      {error && (
        <p className={styles.subsError} role="alert">
          {error}
        </p>
      )}
      {quota && (
        <p className={styles.subsNote}>
          {tx.quota(quota.remaining, renewal(quota))}
        </p>
      )}
      {results && results.length === 0 && (
        <p className={styles.subsNote}>{tx.none}</p>
      )}
      {results && results.length > 0 && (
        <ul className={styles.subsResults}>
          {results.map((r) => {
            const done = r.saved || added.includes(r.id);
            return (
              <li key={r.id}>
                <span className={styles.subsRelease}>
                  {r.release || tx.noName}
                </span>
                <span className={styles.subsMeta}>
                  {[
                    tx.language(r.language),
                    r.hash_match ? tx.exact : "",
                    r.hearing_impaired ? tx.sdh : "",
                    r.machine_made ? tx.machine : "",
                    tx.downloads(r.downloads),
                  ]
                    .filter(Boolean)
                    .join(" · ")}
                </span>
                <button
                  type="button"
                  className={styles.subsButton}
                  disabled={busy !== "" || done || quota?.remaining === 0}
                  onClick={() => add(r)}
                >
                  {done ? tx.added : busy === r.id ? tx.adding : tx.add}
                </button>
              </li>
            );
          })}
        </ul>
      )}
      {credit && (
        <p className={styles.subsNote}>
          <a href="https://opensubtitles.com" target="_blank" rel="noreferrer">
            {credit}
          </a>
        </p>
      )}
    </section>
  );
}
