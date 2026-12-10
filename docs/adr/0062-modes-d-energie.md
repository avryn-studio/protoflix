# ADR 0062 — Modes d'énergie des conversions : trois modes, leur coût mesuré sur la machine, et tout le détail réglable

- Statut : proposé (2026-12-06), à la demande du propriétaire : relier le modèle d'une carte (places mises en commun entre carte et hybride) et celui de plusieurs cartes (ADR 0061), tout rendre réglable dans l'administration, trois modes (économie d'énergie, performances modérées, performances maximales) avec leurs avantages et leurs coûts, et un banc rapide du serveur pour les caler sur la vraie machine.
- Complète : ADR 0061 (plusieurs cartes, § 6 « Tout se règle dans l'administration »), le mode hybride, le prêt des places (`transcoding/release.go`), « ne jamais mettre en pause » (`keepup.go`).
- Partage : la session des conversions (« Étude complète FFMPEG ») fait le côté `internal/transcoding` (modèles reliés, valeurs des modes, estimation, banc) ; la session architecture fait les réglages, l'API et l'administration. L'interface entre les deux est au § 3.

## Contexte

Les choix des conversions sont aujourd'hui en trois morceaux, chacun avec sa clé dans la table `settings` et sa route :

- `transcoding.hybrid` : décoder sur le processeur quand la carte est pleine (`/admin/server/transcoding`, `hybrid_decode`) ;
- l'avance du prêt des places (`release_ahead_minutes`, 2 à 30 min, 10 par défaut), sur la même route ; on ne peut pas couper le prêt ;
- `transcoding.placement` : toutes les cartes ou une seule, les chaînes écartées, l'ordre, les places, la réserve, le processeur seul (`/admin/transcoding/placement`, ADR 0061).

Il y a aussi deux modèles de places : avec une carte, ses places sont mises en commun entre conversions tout sur la carte et conversions hybrides (`Hardware.DecodePlaces`, `pooled`) ; avec plusieurs cartes, les conversions se partagent les cartes selon leur vitesse (`release_pool.go`), sans hybride.

Pour un particulier, ces réglages ne disent pas ce qu'ils coûtent. Ce qu'il demande, c'est : « combien de personnes peuvent regarder en même temps, combien ça consomme, et qu'est-ce qui limite ? »

## Décision

### 1. Un seul réglage : `transcoding.policy`

- **Un objet**, en JSON dans `settings` (clé `transcoding.policy`), avec qui l'a changé et quand, comme les autres réglages.
- **Il reprend les trois morceaux.** Une migration copie une fois `transcoding.hybrid`, l'avance du prêt et `transcoding.placement` dans `transcoding.policy`. Un serveur qui n'en avait aucun reçoit le mode par défaut.
- **Les anciennes routes restent** : `GET /admin/server/transcoding` rend toujours `hybrid_decode`, `hybrid_available`, `release_ahead_minutes` et `when_too_slow` (la TV et le téléphone les lisent) ; `PUT` sur elle, ou sur `/admin/transcoding/placement`, change le même objet et le fait passer en mode `custom` s'il s'écarte du mode choisi.
- La règle « trop lent » (`when_too_slow`) reste à part : elle dit ce que fait une lecture qui ne suit pas, pas où elle tourne.

### 2. Trois modes, et « personnalisé »

| Mode | Pour qui | Ce qu'il fait (valeurs exactes par machine : `Preset`, § 3) |
|---|---|---|
| `eco` — Économie d'énergie | un serveur qui tourne jour et nuit, peu de lectures à la fois | une chaîne, celle qui consomme le moins à image égale (un iGPU avant une carte dédiée) ; pas d'hybride ; pas de processeur seul ; les places rendues tôt, pour que la carte s'endorme ; **70 % de chaque puce** (budget, ci-dessous) |
| `balanced` — Performances modérées (défaut) | la plupart des foyers | **exactement les réglages d'aujourd'hui** : une carte, pas d'hybride, le processeur seul permis, prêt des places à 10 min |
| `max` — Performances maximales | beaucoup de lectures à la fois | toutes les cartes, l'hybride, le processeur seul, le prêt des places |
| `custom` — Personnalisé | dès qu'un détail est changé | les valeurs gardées telles quelles |

- **Le budget de chaque puce** (`Policy.Budget`, `budget_percent`, ajouté le 2026-12-10 à la demande du propriétaire : « un vrai mode énergétique », réglé par le banc et pas par puce). Un mode s'autorise une part de ce que chaque chaîne tient : de son temps, là où le banc a mesuré ce que coûte chaque conversion (§ 4, modèle de coût) ; de ses places ailleurs. Au-delà, un nouveau spectateur est refusé, même si la puce pourrait encore le tenir : c'est le but d'`eco` (le propriétaire : « Eco peut refuser des spectateurs, c'est le but »). `eco` : 70 % ; `balanced` et `max` : tout ; `custom` : de 50 à 100 %. Le nombre de places donné à la main par l'administrateur n'est pas réduit. Sur une machine à une seule puce (le N100), c'est ce qui distingue `eco` des deux autres, qui y servent autant.
- **Le partage des places est jugé par le banc, chaîne par chaîne** (2026-12-10) : une chaîne limitée par son débit n'y gagne rien, une conversion arrêtée en avance devant tout refaire plus tard ; une chaîne limitée par son nombre de sessions ou sa mémoire y gagne. Les modes ne l'allument que là où il ajoute au moins un spectateur ; `custom` peut l'allumer ailleurs, averti.
- **Le serveur garde le nom du mode, pas ses valeurs.** Une version qui affine un mode s'applique d'elle-même chez ceux qui l'ont choisi ; `custom` garde ses valeurs. Comme `balanced` vaut les réglages d'aujourd'hui, une mise à jour ne change rien chez personne.
- **Les chaînes changent d'un démarrage à l'autre** (pilote, carte ajoutée, nouvelle chaîne DirectX/AMF sous Windows) : une chaîne nommée dans les réglages et absente est ignorée, sans erreur ; une chaîne nouvelle suit le mode, et en `custom` les règles par défaut d'ADR 0061.
- **Rien de ce qui tourne n'est touché** par un changement : il vaut pour les conversions qui commencent, comme aujourd'hui.

### 3. L'interface entre les réglages et les conversions

Dans `internal/transcoding/policy.go` (fait par la session des conversions, d'abord avec des chiffres provisoires tirés des capacités, ×1,5 quand le prêt est permis) :

```go
const ModeEco, ModeBalanced, ModeMax, ModeCustom = "eco", "balanced", "max", "custom"
var Modes = []string{ModeEco, ModeBalanced, ModeMax} // les trois montrés

type Policy struct {
    Mode         string        `json:"mode"`
    Placement                  // AllCards, Disabled, Order, MaxEncodes, Reserve, Processor (ADR 0061)
    Hybrid       bool          `json:"hybrid"`  // sort de Placement : vaut avec une carte comme avec toutes
    Release      bool          `json:"release"` // false : aucune conversion arrêtée en avance, chacune garde sa place
    ReleaseAhead time.Duration `json:"release_ahead"` // 2 à 30 min
}

func DefaultPolicy() Policy                                  // « balanced » : les réglages d'avant
func Preset(mode string, chains []ChainState, b *Bench) Policy // pur ; mode inconnu : le défaut
func (m *Manager) Policy() Policy
func (m *Manager) SetPolicy(p Policy)       // d'un coup, pour ce qui commence
func (m *Manager) Chains() []ChainState     // existe déjà (ADR 0061) ; attend la détection
func (m *Manager) Estimate(p Policy) Estimate
func (m *Manager) SetBench(b *Bench)        // le banc gardé dans les réglages, au démarrage

type Estimate struct {
    Viewers4K, Viewers1080 int     // lectures des deux sources de référence, ensemble, sans attente
    WattsIdle, WattsBusy   float64 // à vide, et à pleine charge de ce mode
    CPUShare               float64 // part du processeur à pleine charge, 0 à 1
    Limits                 []string // decoder, nvenc_sessions, cpu, memory, vram, chains
    Measured               bool     // false : d'après la sorte de carte
}

type Bench struct {
    Fingerprint string                // chaînes, pilotes, notre FFmpeg, modèle et nombre de processeurs logiques
    At          time.Time
    Chains      map[string]ChainBench // par nom de chaîne, le processeur compris
}
type ChainBench struct {
    Viewers4K, Viewers1080, Hybrid4K int
    WattsIdle, WattsBusy             float64
    WattsMeasured                    bool
    CPUShare                         float64
    Limits                           []string
}
```

Côté réglages, l'API parle en minutes (`release_ahead_minutes`) ; la conversion se fait à la frontière (`playback/policy.go`). Le banc lui-même (`RunBench`, `Fingerprint`) vient ensuite, côté conversions.

- **Les deux sources de référence** (`Viewers4K`, `Viewers1080`) sont celles du banc : toutes les machines se comparent de la même façon.
- `Preset` est pur : l'administration se teste contre lui avec un faux `Manager`.
- `Limits` est dit en mots dans l'administration (« limité par le décodeur de la carte », « par le processeur », « par la mémoire de la carte ») : c'est ce que les utilisateurs demandent.

### 4. Le banc rapide

- **Ce qu'il mesure**, chaîne par chaîne, en quelques secondes chacune, en reprenant l'essai des chaînes du démarrage : combien de conversions de chacune des deux sources tiennent au-dessus de 1,2 fois le temps réel, ce qui les borne, et les watts là où la machine les donne (`nvidia-smi` power.draw, RAPL `/sys/class/powercap`, hwmon AMD). Ailleurs, les watts sont estimés et marqués comme tels.
- **Quand il tourne** : seulement quand son empreinte change, jamais à chaque démarrage. L'empreinte réunit les noms des chaînes, les versions des pilotes, la version de notre FFmpeg, le modèle du processeur et son nombre de processeurs logiques (l'hybride en dépend). Une mise à jour de FFmpeg ou d'un pilote le relance donc d'elle-même.
- **Comment** : en arrière-plan, comme une tâche de la file (`transcoding.bench`), visible dans Tâches, après le démarrage et hors des heures de lecture : une lecture qui commence l'interrompt, il reprendra plus tard. Un bouton « Remesurer » le relance.
- **Le résultat** (`Bench`) est gardé dans `settings` (`transcoding.bench`), avec son empreinte et sa date. Sans banc encore, `Preset` et `Estimate` se fondent sur la sorte de carte, `Measured` à faux.

### 5. L'API

- `GET /api/v1/admin/transcoding/policy` : le réglage, les chaînes (`Chains`), et pour chacun des trois modes ce qu'il vaut sur cette machine (`Preset`) et son `Estimate`, avec la date du banc.
- `PUT /api/v1/admin/transcoding/policy` : un mode (`{"mode": "eco"}`), ou `custom` avec chaque champ.
- `POST /api/v1/admin/transcoding/bench` : relance le banc ; rend la tâche.
- Les routes d'aujourd'hui restent (§ 1).

### 6. L'administration

Page du serveur, « Conversions » :

1. **Les trois modes en tête**, côte à côte, le choisi marqué. Chacun dit en chiffres ce qu'il donne et ce qu'il coûte sur cette machine : lectures 4K et 1080p, watts à vide et en charge, part du processeur, et ce qui le borne. « Estimé » quand rien n'est encore mesuré, avec la date du banc sinon.
2. **Le détail en dessous**, replié : chaque chaîne (s'en servir, ses places), l'ordre, la réserve, l'hybride, le processeur seul, le prêt des places et son avance. Changer un détail fait passer en « Personnalisé » ; revenir à un mode reprend ses valeurs.
3. **« Remesurer »**, avec l'état du banc.

## Conséquences

- Un utilisateur choisit d'après ce que sa machine fait vraiment, pas d'après des noms de réglages.
- Les anciennes routes et les anciennes applications continuent de marcher ; la TV et le téléphone n'ont rien à changer.
- Le banc coûte quelques secondes par chaîne, une fois par changement de matériel, de pilote ou de FFmpeg.
- Les valeurs exactes des modes viennent des mesures du banc sur le portable (RTX 3050 + Vega), la tour (GTX 1080 + Vega) et le N100 ; elles seront notées dans `engine/ffmpeg/README.md`.
- **Hors de cette décision** : un mode qui change seul selon l'heure ou la charge ; le réglage par compte.
