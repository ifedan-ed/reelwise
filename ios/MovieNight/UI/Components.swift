import SwiftUI
import MovieNightKit

// The app's shared pieces: posters, wide cards, rows, grids, the error and
// empty states, and the toast. System components and SF Symbols wherever
// one fits, in the system's own light and dark colours, with the website's
// gold as the accent (Assets: AccentColor).

/// Where a tap on a card goes.
enum Route: Hashable {
    case title(media: String, id: Int)
    case season(show: Int, number: Int, episode: Int?)
    case person(Int)
    case list(Int)
    case collection(String)
    case browse(key: String, tab: String, title: String)
    case link(code: String?)
    case devices, emails, requests, approvals, subtitles, jellyfin, notifications, saved
}

extension Card {
    var route: Route { .title(media: mediaType, id: tmdbId) }
}

/// A row's heading, with "See all" when the row has more.
struct SectionHeader: View {
    let title: String
    var subtitle: String? = nil
    var more: Route? = nil

    var body: some View {
        HStack(alignment: .firstTextBaseline) {
            VStack(alignment: .leading, spacing: 2) {
                Text(title).font(.title3.weight(.bold))
                if let subtitle, !subtitle.isEmpty {
                    Text(subtitle).font(.subheadline).foregroundStyle(.secondary)
                }
            }
            Spacer()
            if let more {
                NavigationLink(value: more) {
                    Image(systemName: "chevron.right").font(.body.weight(.semibold))
                        .frame(width: 44, height: 44)
                }
                .accessibilityLabel("See all: \(title)")
            }
        }
        .padding(.horizontal)
        .padding(.top, 14)
    }
}

/// A poster with the person's badges: in the library, downloading,
/// requested, on the watchlist; rated or seen.
struct PosterCard: View {
    @Environment(AppModel.self) private var model
    let card: Card
    var width: CGFloat = 116
    /// An episode's card (Recently watched): its own rating and heart.
    var episode: (season: Int, episode: Int, favorite: Bool, rating: Int?)? = nil
    var caption: String? = nil

    var body: some View {
        let s = model.titles.state(card.key, fallback: card.titleState)
        VStack(alignment: .leading, spacing: 6) {
            ZStack {
                RemoteImage(path: card.poster, width: width)
                if card.poster == nil {
                    Text(card.title).font(.footnote.weight(.semibold)).multilineTextAlignment(.center)
                        .foregroundStyle(.secondary).padding(8)
                }
            }
            .frame(width: width, height: width * 1.5)
            .clipShape(RoundedRectangle(cornerRadius: 10, style: .continuous))
            .overlay(alignment: .topTrailing) { cornerBadge(s).padding(6) }
            .overlay(alignment: .topLeading) { seenBadge(s).padding(6) }
            Text(card.title).font(.footnote.weight(.semibold)).lineLimit(2)
                .frame(width: width, alignment: .leading)
            if let caption {
                Text(caption).font(.caption).foregroundStyle(.secondary).lineLimit(1)
            }
        }
        .frame(width: width)
        .contentShape(Rectangle())
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(episode.map { "\(card.title), season \($0.season) episode \($0.episode)" } ?? card.title)
        .accessibilityAddTraits(.isButton)
    }

    @ViewBuilder private func cornerBadge(_ s: TitleState) -> some View {
        if s.inLibrary {
            badge("checkmark", .green)
        } else if s.request == "processing" || s.request == "partial" {
            badge("arrow.down", .accentColor)
        } else if s.request == "pending" || s.request == "approval" {
            badge("clock", .blue)
        } else if s.watchlist {
            badge("bookmark.fill", .black.opacity(0.65), tint: .accentColor)
        }
    }

    @ViewBuilder private func seenBadge(_ s: TitleState) -> some View {
        let rating = episode != nil ? episode?.rating : s.rating
        let seen = episode != nil || s.watched > 0
        if let rating {
            pill(Image(systemName: "star.fill").foregroundStyle(Color.accentColor), "\(rating)")
        } else if seen {
            pill(Image(systemName: "checkmark").foregroundStyle(.green), "Seen")
        }
    }

    private func badge(_ symbol: String, _ bg: Color, tint: Color = .white) -> some View {
        Image(systemName: symbol).font(.caption.weight(.bold)).foregroundStyle(tint)
            .frame(width: 26, height: 26).background(bg, in: Circle())
    }

    private func pill(_ icon: some View, _ text: String) -> some View {
        HStack(spacing: 3) { icon; Text(text).foregroundStyle(.white) }
            .font(.caption2.weight(.bold)).padding(.horizontal, 7).frame(height: 22)
            .background(.black.opacity(0.65), in: Capsule())
    }
}

/// A row of posters, scrolled sideways.
struct PosterRowView: View {
    let title: String
    var subtitle: String? = nil
    let items: [Card]
    var more: Route? = nil

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            SectionHeader(title: title, subtitle: subtitle, more: more)
            ScrollView(.horizontal, showsIndicators: false) {
                LazyHStack(alignment: .top, spacing: 12) {
                    ForEach(items) { c in
                        NavigationLink(value: c.route) { PosterCard(card: c) }
                            .buttonStyle(.plain)
                    }
                }
                .padding(.horizontal)
            }
        }
    }
}

/// A Continue watching / Up next card: the picture with the title, a play
/// button and the progress; an episode nobody has yet gets Request instead.
struct WideCard: View {
    @Environment(AppModel.self) private var model
    let item: UpNextItem
    var width: CGFloat = 300
    @State private var live: TitleState?
    @State private var busy = false

    var body: some View {
        let waiting = UpNextAction.isWaiting(item)
        Button { open() } label: {
            ZStack(alignment: .bottomLeading) {
                RemoteImage(path: item.backdrop ?? (item.imageItem == nil ? item.still : nil), size: "w780", width: width, url: jellyfinImage)
                LinearGradient(colors: [.clear, .black.opacity(0.75)], startPoint: .center, endPoint: .bottom)
                HStack(alignment: .bottom) {
                    VStack(alignment: .leading, spacing: 2) {
                        Text(item.title).font(.headline).lineLimit(1)
                        if let sub = item.subtitle ?? item.runtimeMin.map({ "\($0) min" }) {
                            Text(sub).font(.subheadline).foregroundStyle(.white.opacity(0.8)).lineLimit(1)
                        }
                    }
                    .foregroundStyle(.white)
                    Spacer(minLength: 8)
                    if !waiting {
                        Image(systemName: "play.fill").font(.body.weight(.bold)).foregroundStyle(.black)
                            .frame(width: 40, height: 40).background(.white, in: Circle())
                    }
                }
                .padding(12)
                if item.progress > 0 {
                    GeometryReader { g in
                        Rectangle().fill(Color.accentColor).frame(width: g.size.width * CGFloat(max(3, item.progress)) / 100, height: 4)
                            .frame(maxHeight: .infinity, alignment: .bottom)
                    }
                }
                if item.isNew {
                    Text("New").font(.caption.weight(.heavy)).foregroundStyle(.black)
                        .padding(.horizontal, 8).padding(.vertical, 3).background(Color.accentColor, in: Capsule())
                        .padding(10).frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
                }
            }
            .frame(width: width, height: width * 9 / 16)
            .clipShape(RoundedRectangle(cornerRadius: 12, style: .continuous))
        }
        .buttonStyle(.plain)
        .overlay(alignment: .topTrailing) {
            if waiting { requestButton.padding(10) }
        }
        .accessibilityLabel(item.subtitle.map { "\(item.title), \($0)" } ?? item.title)
    }

    /// Jellyfin's own picture, through the server, when the card has no TMDB one.
    private var jellyfinImage: URL? {
        guard item.backdrop == nil, let id = item.seriesItem ?? item.imageItem else { return nil }
        return model.api.absolute("/api/v1/img/jf/\(id)?kind=Backdrop&w=780")
    }

    @ViewBuilder private var requestButton: some View {
        switch UpNextAction.of(item, live: live, profile: model.me?.profile) {
        case .play:
            EmptyView()
        case let .request(season):
            Button {
                Task { await request(season) }
            } label: {
                Label(busy ? "Requesting" : "Request", systemImage: "arrow.down.circle.fill")
                    .font(.subheadline.weight(.semibold))
            }
            .buttonStyle(.borderedProminent)
            .disabled(busy)
            .accessibilityIdentifier("upnext-request")
        case let .status(symbol, label, spoken, _):
            Label(label, systemImage: symbol).font(.subheadline.weight(.semibold))
                .padding(.horizontal, 10).padding(.vertical, 6)
                .background(.ultraThinMaterial, in: Capsule())
                .accessibilityLabel(spoken ?? label)
                .accessibilityIdentifier("upnext-status")
        }
    }

    private func request(_ season: Int) async {
        guard let key = item.key, let id = item.tmdbId else { return }
        busy = true
        defer { busy = false }
        struct In: Encodable { var seasons: [Int] }
        do {
            let r: RequestOut = try await model.api.post(API.titlePath("tv", id) + "/request", In(seasons: [season]))
            live = r.state
            model.titles.setRequest(key, r.state, base: nil)
            model.say(r.already ? "Already requested" : "Requested \(item.title), season \(season)")
        } catch { model.fail(error) }
    }

    private func open() {
        if item.mediaType == "tv", let id = item.tmdbId, let s = item.season, let e = item.episode {
            if UpNextAction.isWaiting(item) {
                model.pendingLink = .season(show: id, number: s, episode: e)
            } else {
                model.play = PlayRequest(media: "tv", tmdbId: id, season: s, episode: e)
            }
        } else if let id = item.tmdbId, let m = item.mediaType {
            if item.playable { model.play = PlayRequest(media: m, tmdbId: id) } else { model.pendingLink = .title(media: m, id: id) }
        }
    }
}

/// An endless grid of posters for a Pager.
struct CardGrid<Header: View>: View {
    @Environment(AppModel.self) private var model
    let pager: Pager
    var empty: String = "Nothing here yet."
    @ViewBuilder var header: () -> Header
    /// Where the list stands, and the poster the person scrolled to. An
    /// iPhone Duo opened, closed or turned changes the number of columns, and
    /// iOS then keeps the distance scrolled, not the poster: the list goes
    /// back to `kept` itself (`settle`).
    @State private var place = GridPlace()
    @State private var kept = 0
    /// The width `kept` was last right for.
    @State private var settled: CGFloat = 0
    /// The top of what is seen, under the title bar.
    @State private var edge: CGFloat = 0

    var body: some View {
        ScrollViewReader { proxy in
        ScrollView {
            header()
            LazyVGrid(columns: [GridItem(.adaptive(minimum: GridPlace.least, maximum: 160), spacing: GridPlace.gap, alignment: .top)], spacing: GridPlace.rowGap) {
                ForEach(pager.items) { c in
                    NavigationLink(value: c.route) {
                        GeometryReader { g in PosterCard(card: c, width: g.size.width) }
                            .aspectRatio(0.5, contentMode: .fit)
                    }
                    .buttonStyle(.plain)
                    .onAppear { if c.key == pager.items.last?.key { Task { await pager.next(model) } } }
                }
            }
            .onGeometryChange(for: GridPlace.self) { [edge] g in
                GridPlace(width: g.size.width, scrolled: edge - g.frame(in: .global).minY)
            } action: { place = $0 }
            .padding(.horizontal)
            if pager.loading {
                ProgressView().padding()
            } else if let e = pager.error {
                ErrorBox(message: e) { Task { await pager.refresh(model) } }
            } else if pager.items.isEmpty {
                ContentUnavailableView(empty, systemImage: "film.stack")
            } else if let note = pager.note {
                Text(note).font(.footnote).foregroundStyle(.secondary).padding()
            }
        }
        .onGeometryChange(for: CGFloat.self) { $0.frame(in: .global).minY } action: { edge = $0 }
        .task(id: place) { await settle(proxy) }
        .refreshable { await pager.refresh(model) }
        }
    }

    /// Runs again at each new place. Scrolled: that is the poster to keep.
    /// Another width: back to the kept one, until the list has come to rest.
    private func settle(_ proxy: ScrollViewProxy) async {
        do {
            if place.width == settled {
                try await Task.sleep(nanoseconds: 300_000_000)
                kept = place.first
            } else {
                try await Task.sleep(nanoseconds: 300_000_000)
                // At its beginning a list stays there, with what is above it.
                if kept > 0, pager.items.indices.contains(kept) { proxy.scrollTo(pager.items[kept].id, anchor: .top) }
                try await Task.sleep(nanoseconds: 700_000_000)
                settled = place.width
            }
        } catch {}
    }
}

/// Which poster is first on the screen, in CardGrid's grid.
struct GridPlace: Equatable {
    static let least: CGFloat = 104, gap: CGFloat = 10, rowGap: CGFloat = 16
    var width: CGFloat = 0
    var first = 0

    init() {}

    /// `scrolled`: how far the grid's top is above what is seen.
    init(width: CGFloat, scrolled: CGFloat) {
        self.width = width
        let columns = max(1, ((width + Self.gap) / (Self.least + Self.gap)).rounded(.down))
        // A card is twice as tall as it is wide.
        let row = (width - (columns - 1) * Self.gap) / columns * 2 + Self.rowGap
        guard row > Self.rowGap else { return }
        first = max(0, Int((scrolled / row).rounded())) * Int(columns)
    }
}

/// What went wrong, in the server's words, with Try again.
struct ErrorBox: View {
    let message: String
    var retry: (() -> Void)? = nil

    var body: some View {
        ContentUnavailableView {
            Label(message, systemImage: "exclamationmark.triangle")
                .font(.headline)
        } actions: {
            if let retry { Button("Try again", action: retry).buttonStyle(.bordered) }
        }
    }
}

/// The toast at the bottom, gone by itself.
struct ToastHost: ViewModifier {
    @Environment(AppModel.self) private var model

    func body(content: Content) -> some View {
        content.overlay(alignment: .bottom) {
            if let t = model.toast {
                Label(t.text, systemImage: t.error ? "exclamationmark.circle.fill" : "checkmark.circle.fill")
                    .font(.subheadline.weight(.semibold))
                    .padding(.horizontal, 16).padding(.vertical, 12)
                    .background(.regularMaterial, in: Capsule())
                    .shadow(color: .black.opacity(0.15), radius: 12, y: 4)
                    .padding(.horizontal, 20).padding(.bottom, 64)
                    .transition(.move(edge: .bottom).combined(with: .opacity))
                    .id(t.id)
                    .task(id: t.id) {
                        try? await Task.sleep(nanoseconds: 2_600_000_000)
                        if model.toast?.id == t.id { withAnimation { model.toast = nil } }
                    }
                    .accessibilityAddTraits(.isStaticText)
            }
        }
        .animation(.spring(duration: 0.3), value: model.toast)
    }
}

extension View {
    func toasts() -> some View { modifier(ToastHost()) }
}
