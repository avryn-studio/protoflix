package naming

import "testing"

// Names met in real libraries, French release habits first. Most come from the
// corpus of Pixel Server's Jellyfin study.
func TestCorpusOfRealFilmNames(t *testing.T) {
	for _, c := range []struct {
		rel  string
		want Movie
	}{
		{"Inception.2010.1080p.BluRay.x264-SPARKS.mkv", Movie{Title: "Inception", Year: 2010}},
		{"L&#039;inspecteur Harry (1971).mkv", Movie{Title: "L'inspecteur Harry", Year: 1971}},
		{"L&#039;inspecteur.Harry.1971.MULTi.1080p.mkv", Movie{Title: "L'inspecteur Harry", Year: 1971}},
		{"Fast &amp; Furious (2009).mkv", Movie{Title: "Fast & Furious", Year: 2009}},
		{"Thelma & Louise (1991).mkv", Movie{Title: "Thelma & Louise", Year: 1991}},
		{"The.Matrix.1999.MULTi.VFF.2160p.HDR.x265-Wawacity.press.mkv", Movie{Title: "The Matrix", Year: 1999}},
		{"[www.Cpasbien.com] Intouchables.2011.FRENCH.720p.BluRay.x264.mkv", Movie{Title: "Intouchables", Year: 2011}},
		{"Le.Fabuleux.Destin.d.Amelie.Poulain.2001.TRUEFRENCH.1080p.mkv", Movie{Title: "Le Fabuleux Destin d Amelie Poulain", Year: 2001}},
		{"1917.2019.MULTi.1080p.WEB-DL.mkv", Movie{Title: "1917", Year: 2019}},
		{"Alien.3.1992.1080p.BluRay.mkv", Movie{Title: "Alien 3", Year: 1992}},
		{"Rocky.II.1979.VFQ.720p.mkv", Movie{Title: "Rocky II", Year: 1979}},
		{"Le Grand Bleu (1988)/Le Grand Bleu (1988).mkv", Movie{Title: "Le Grand Bleu", Year: 1988}},
		{"Harry Potter/Harry.Potter.a.l.Ecole.des.Sorciers.2001.FRENCH.1080p.mkv", Movie{Title: "Harry Potter a l Ecole des Sorciers", Year: 2001}},
		{"Lawrence of Arabia (1962)/Lawrence of Arabia (1962) CD1.mkv", Movie{Title: "Lawrence of Arabia", Year: 1962}},
		{"Kill Bill Vol 1 (2003)/Kill.Bill.Vol.1.2003.part1.mkv", Movie{Title: "Kill Bill Vol 1", Year: 2003}},
		{"[SubsPlease] Kimi no Na wa (2016) [1080p].mkv", Movie{Title: "Kimi no Na wa", Year: 2016}},
		{"Telechargements divers/Parasite.2019.KOREAN.1080p.WEBRip.x264.mkv", Movie{Title: "Parasite", Year: 2019}},
		{"Leon (1994)/Leon.The.Professional.1994.Extended.1080p.mkv", Movie{Title: "Leon", Year: 1994, Edition: "Extended"}},
		{"OSS.117.Le.Caire.Nid.d.Espions.2006.FRENCH.1080p.BluRay.x264-LOST.mkv", Movie{Title: "OSS 117 Le Caire Nid d Espions", Year: 2006}},
		{"Les.Visiteurs.1993.FRENCH.DVDRip.XviD.mkv", Movie{Title: "Les Visiteurs", Year: 1993}},
		{"The.Dark.Knight.2008.SUBFRENCH.1080p.mkv", Movie{Title: "The Dark Knight", Year: 2008}},
		{"Gladiator.2000.REMASTERED.1080p.BluRay.x265.10bit-RARBG.mp4", Movie{Title: "Gladiator", Year: 2000}},
		{"Interstellar (2014) [1080p] [YTS.MX].mp4", Movie{Title: "Interstellar", Year: 2014}},
		{"Le Seigneur des anneaux - La Communauté de l'anneau (2001).mkv", Movie{Title: "Le Seigneur des anneaux La Communauté de l'anneau", Year: 2001}},
		{"Spider-Man.No.Way.Home.2021.1080p.mkv", Movie{Title: "Spider-Man No Way Home", Year: 2021}},
		{"WALL-E.2008.mkv", Movie{Title: "WALL-E", Year: 2008}},
		{"Mission.Impossible.Fallout.2018.MULTi.HDLight.1080p-Wawacity.press.mkv", Movie{Title: "Mission Impossible Fallout", Year: 2018}},
		{"Les.Bronzes.font.du.ski.1979.FRENCH.mkv", Movie{Title: "Les Bronzes font du ski", Year: 1979}},
		{"Alien.1979.Directors.Cut.mkv", Movie{Title: "Alien", Year: 1979, Edition: "Director's Cut"}},
		{"Les Visiteurs.mkv", Movie{Title: "Les Visiteurs"}},
		{"Intouchables.FRENCH.1080p.mkv", Movie{Title: "Intouchables"}},
		{"Mad.Max.Fury.Road.MULTi.VFF.1080p.WEB.x264-Wawacity.press.mkv", Movie{Title: "Mad Max Fury Road"}},
		{"Le.Prenom.TRUEFRENCH.720p.BluRay.x264.mkv", Movie{Title: "Le Prenom"}},
		{"Bienvenue chez les Ch'tis (2008)/Bienvenue.chez.les.Chtis.2008.FRENCH.1080p.mkv", Movie{Title: "Bienvenue chez les Ch'tis", Year: 2008}},

		// Balises seen in real libraries here.
		{"Resident.Evil.2026.MULTi.2160p.WEB.H265-SUPERFLU-wawacity.WINE.mkv", Movie{Title: "Resident Evil", Year: 2026}},
		{"The.Dog.Stars.2026.MULTi.VF2.4KLight.DV.HDR10_.WEBRip.DDP5.1.Atmos.x265-[BATGirl]-wawacity.WINE.mkv", Movie{Title: "The Dog Stars", Year: 2026}},
		{"Spider-Man.Brand.New.Day.2026.MULTi.TRUEFRENCH.2160p.4Klight.HDR.DV.WEB-DL.H265-Slay3R-wawacity.SKIN.mkv", Movie{Title: "Spider-Man Brand New Day", Year: 2026}},
		{"Les.Parfaits.Arnaques.En.Famille.2026.FRENCH.1080p.WEB.H264-SUPPLY-wawacity.WINE.mkv", Movie{Title: "Les Parfaits Arnaques En Famille", Year: 2026}},

		// Tags at the end, with or without anything technical.
		{"Les.Visiteurs.FRENCH.mkv", Movie{Title: "Les Visiteurs"}},
		{"Le.Chant.du.Loup.VOSTFR.mkv", Movie{Title: "Le Chant du Loup"}},
		{"Amelie.VF.HDLight.1080p.mkv", Movie{Title: "Amelie"}},
		{"La.Vie.d.Adele.SUBFRENCH.WEBRip.mkv", Movie{Title: "La Vie d Adele"}},
		{"Ratatouille.VFQ.mkv", Movie{Title: "Ratatouille"}},
		{"Le Fabuleux Destin FRENCH 10bit HEVC.mkv", Movie{Title: "Le Fabuleux Destin"}},

		// Site watermarks.
		{"www.Torrent9.ph - Inception.mkv", Movie{Title: "Inception"}},
		{"Wawacity.press_Le.Grand.Bleu.mkv", Movie{Title: "Le Grand Bleu"}},
		{"Inception-Wawacity.press.mkv", Movie{Title: "Inception"}},
		{"Inception.2010-wawacity.WINE.mkv", Movie{Title: "Inception", Year: 2010}},

		// Encoded like an address.
		{"Madame+Web+%282024%29+MULTi+1080p+WEB.mkv", Movie{Title: "Madame Web", Year: 2024}},
		{"Le%20Grand%20Bleu%20(1988).mkv", Movie{Title: "Le Grand Bleu", Year: 1988}},

		// Words of real titles that look like tags: they are not.
		{"The.French.Connection.1971.1080p.mkv", Movie{Title: "The French Connection", Year: 1971}},
		{"The.French.Connection.mkv", Movie{Title: "The French Connection"}},
		{"The French Dispatch (2021).mkv", Movie{Title: "The French Dispatch", Year: 2021}},
		{"Charlottes.Web.2006.1080p.mkv", Movie{Title: "Charlottes Web", Year: 2006}},
		{"Charlottes Web.mkv", Movie{Title: "Charlottes Web"}},
		{"Internal.Affairs.1990.mkv", Movie{Title: "Internal Affairs", Year: 1990}},
		{"A.Complete.Unknown.2024.MULTi.1080p.mkv", Movie{Title: "A Complete Unknown", Year: 2024}},
		{"The.Proper.Way.mkv", Movie{Title: "The Proper Way"}},
		{"Web.Junkie.2013.mkv", Movie{Title: "Web Junkie", Year: 2013}},
		{"Who.Is.America.mkv", Movie{Title: "Who Is America"}},
	} {
		if got := ParseMovie(c.rel); got != c.want {
			t.Errorf("ParseMovie(%q)\n got %+v\nwant %+v", c.rel, got, c.want)
		}
	}
}

func TestCorpusOfRealEpisodeNames(t *testing.T) {
	for _, c := range []struct {
		rel             string
		series          string
		year            int
		season, episode int
	}{
		{"Breaking Bad/Season 1/Breaking.Bad.S01E01.720p.BluRay.x264.mkv", "Breaking Bad", 0, 1, 1},
		{"Le Bureau des Légendes/Saison 1/Le.Bureau.des.Legendes.S01E01.FRENCH.1080p.mkv", "Le Bureau des Légendes", 0, 1, 1},
		{"Money Heist/S01/Money.Heist.S01E02.1080p.mkv", "Money Heist", 0, 1, 2},
		{"Marvels Daredevil/Saison 1/Marvels.Daredevil.S01E01.1080p.NF.WEB-DL.mkv", "Marvels Daredevil", 0, 1, 1},
		{"Battlestar Galactica (1978)/Season 1/Battlestar.Galactica.1978.S01E01.mkv", "Battlestar Galactica", 1978, 1, 1},
		{"Friends/Friends.1x07.mkv", "Friends", 0, 1, 7},
		{"Kaamelott/Saison 1/Kaamelott - Episode 7.mkv", "Kaamelott", 0, 1, 7},
		{"Kaamelott/Livre 3/Kaamelott - Épisode 12.mkv", "Kaamelott", 0, 3, 12},
		{"The Office (US)/Season 2/The.Office.US.S02E01-E02.mkv", "The Office (US)", 0, 2, 1},
		{"Sherlock/Specials/Sherlock.S00E01.The.Abominable.Bride.mkv", "Sherlock", 0, 0, 1},
		{"Sherlock/Épisodes spéciaux/Sherlock.S00E02.mkv", "Sherlock", 0, 0, 2},
		{"Sherlock/Hors saison/Sherlock.E03.mkv", "Sherlock", 0, 0, 3},
		{"One Piece/[Erai-raws] One Piece - 1071 [1080p].mkv", "One Piece", 0, 1, 1071},
		{"One Piece/One.Piece.S21E1015.1080p.mkv", "One Piece", 0, 21, 1015},
		{"One Piece/Season 21/One Piece - S21E1015 - Roof Piece.mkv", "One Piece", 0, 21, 1015},
		{"Naruto Shippuden/Naruto Shippuden - 001.mkv", "Naruto Shippuden", 0, 1, 1},
		{"Game.of.Thrones.S01E01.720p.HDTV.x264.mkv", "Game of Thrones", 0, 1, 1},
		{"Dark/Saison 02/Dark.S02E01.MULTi.1080p.mkv", "Dark", 0, 2, 1},
		{"The Punisher/Saison 2/Marvels.The.Punisher.S02E07.1080p.NF.WEB-DL.DD5.1.x264-Wawacity.press.mkv", "The Punisher", 0, 2, 7},
		{"Lupin/Partie 1/Lupin.S01E01.MULTi.1080p.mkv", "Lupin", 0, 1, 1},
		{"Lupin/Partie 2/Lupin - Episode 3.mkv", "Lupin", 0, 2, 3},
		{"La Casa de Papel/Part 5/La Casa de Papel - Episode 2.mkv", "La Casa de Papel", 0, 5, 2},
		{"Attack on Titan/Season 1/[HorribleSubs] Shingeki no Kyojin - 01 [1080p].mkv", "Attack on Titan", 0, 1, 1},
		{"Peaky Blinders/S01E01.mkv", "Peaky Blinders", 0, 1, 1},
		{"Mr. Robot/Season 1/mr.robot.s01e01.eps1.0_hellofriend.mov.mkv", "Mr. Robot", 0, 1, 1},
		{"Chernobyl/Chernobyl.Part.1.mkv", "Chernobyl", 0, 1, 1},
		{"Marvels.Agents.of.S.H.I.E.L.D.S01E01.1080p.mkv", "Marvels Agents of S.H.I.E.L.D", 0, 1, 1},
		{"The.Mandalorian.S01.MULTi.VFF.1080p.WEB-DL.x264-Wawacity.press/The.Mandalorian.S01E01.MULTi.1080p.mkv", "The Mandalorian", 0, 1, 1},
		{"Squid.Game.S01.MULTi.1080p.NF.WEB/Squid.Game.S01E01.MULTi.1080p.NF.WEB.mkv", "Squid Game", 0, 1, 1},
		{"The Last of Us (2023)/Season 1/The.Last.of.Us.S01E01.mkv", "The Last of Us", 2023, 1, 1},
		{"Tulsa King/Saison 3/Tulsa.King.S03E10.FINAL.FRENCH.1080p.WEB.H264-TFA-Wawacity.irish.mkv", "Tulsa King", 0, 3, 10},
		{"Lost/Saison 1/Lost_S01E01_(Pilot_Part_One)-Wawacity.FUTBOL.mkv", "Lost", 0, 1, 1},
	} {
		got, ok := ParseEpisode(c.rel)
		if !ok || got.Series != c.series || got.SeriesYear != c.year || got.Season != c.season || got.Episode != c.episode {
			t.Errorf("ParseEpisode(%q)\n got %+v, %v\nwant %s (%d) S%dE%d", c.rel, got, ok, c.series, c.year, c.season, c.episode)
		}
	}
	// What follows the number reads as a title, without the tags.
	for rel, title := range map[string]string{
		"Tulsa King/Saison 3/Tulsa.King.S03E10.FINAL.FRENCH.1080p.WEB.H264-TFA-Wawacity.irish.mkv": "",
		"Lost/Saison 1/Lost_S01E01_(Pilot_Part_One)-Wawacity.FUTBOL.mkv":                           "Pilot Part One",
		"Sherlock/Specials/Sherlock.S00E01.The.Abominable.Bride.mkv":                               "The Abominable Bride",
	} {
		if got, _ := ParseEpisode(rel); got.Title != title {
			t.Errorf("title of %q: %q, want %q", rel, got.Title, title)
		}
	}
	// A loose file with no folder and no number stays unrecognised: there is
	// nothing to attach it to.
	for _, rel := range []string{"random video.mkv", "Film.2010.1080p.mkv"} {
		if got, ok := ParseEpisode(rel); ok {
			t.Errorf("ParseEpisode(%q) = %+v", rel, got)
		}
	}
}
