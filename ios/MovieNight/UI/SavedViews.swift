import SwiftUI
import MovieNightKit
import MovieNightPlayback

/// What "Save offline" is offered for: a film, or one episode.
struct SaveTarget: Hashable {
    var media: String
    var tmdbId: Int
    var season: Int? = nil
    var episode: Int? = nil
    var title: String
    var info: TitleDetail? = nil
    var episodeInfo: Episode? = nil
    var inLibrary: Bool
}

/// "Save offline" on a film's page and in an episode's row; once chosen,
/// the same spot says how far it is and then that it is on this phone.
/// Nothing when the server doesn't make copies or the title isn't here.
struct SaveButton: View {
    @Environment(AppModel.self) private var model
    let target: SaveTarget
    /// An episode's row: small, as its Request button.
    var small = false
    @State private var choosing = false
    @State private var asking = false

    var body: some View {
        let copy = model.saved.copy(media: target.media, tmdbId: target.tmdbId, season: target.season, episode: target.episode)
        Group {
            if let copy {
                Button { asking = true } label: { status(copy) }
                    .accessibilityIdentifier("save-status\(suffix)")
            } else if model.me?.features.saveOffline == true, target.inLibrary {
                Button { choosing = true } label: { label("Save offline", "arrow.down.to.line") }
                    .accessibilityIdentifier("save-offline\(suffix)")
            }
        }
        .buttonStyle(.bordered)
        .controlSize(small ? .small : .regular)
        .sheet(isPresented: $choosing) { SaveSheet(target: target) }
        .confirmationDialog(copy.map { model.saved.line($0, model) } ?? "", isPresented: $asking, titleVisibility: .visible) {
            if let copy {
                if copy.state == .failed { Button("Try again") { model.saved.retry(copy.id) } }
                Button(copy.state == .saving ? "Cancel saving" : "Remove from this phone", role: .destructive) { model.saved.remove(copy.id) }
                Button("Close", role: .cancel) {}
            }
        }
    }

    private var suffix: String { target.episode.map { "-\($0)" } ?? "" }

    @ViewBuilder private func status(_ c: SavedCopy) -> some View {
        switch c.state {
        case .done: label("Saved on this phone", "checkmark.circle.fill")
        case .failed: label("Not saved", "exclamationmark.triangle")
        case .saving: label(model.saved.progress(c, model), "arrow.down.to.line")
        }
    }

    @ViewBuilder private func label(_ text: String, _ symbol: String) -> some View {
        if small {
            Label(text, systemImage: symbol).font(.caption.weight(.semibold)).monospacedDigit()
        } else {
            Label(text, systemImage: symbol).font(.headline).monospacedDigit().frame(maxWidth: .infinity, minHeight: 30)
        }
    }
}

extension SavedFilms {
    /// "Saving 34%", or what it waits for.
    func progress(_ c: SavedCopy, _ model: AppModel) -> String {
        guard c.id == activeId else { return "Waiting to save" }
        if !model.online { return "Waiting for a connection" }
        if model.onMobileData && !mobileData { return "Waiting for Wi-Fi" }
        if waitsForServer { return "Waiting for the server" }
        return "Saving \(percent)%"
    }

    /// One line on a copy: its state, quality and size.
    func line(_ c: SavedCopy, _ model: AppModel) -> String {
        switch c.state {
        case .failed: return c.note ?? "Not saved"
        case .saving: return progress(c, model)
        case .done: return "\(c.quality ?? "Original quality") · \(Self.bytes(c.size))"
        }
    }
}

/// The original, or a smaller copy, each with its size.
struct SaveSheet: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    let target: SaveTarget
    @State private var answer: SaveOut?
    @State private var error: String?
    @State private var busy: String?

    var body: some View {
        NavigationStack {
            List {
                if let answer {
                    Section {
                        ForEach(SaveRules.choices(answer)) { c in
                            Button { Task { await choose(c, answer) } } label: {
                                HStack {
                                    Text(c.quality ?? "Original quality")
                                    Spacer()
                                    if busy == c.id {
                                        ProgressView()
                                    } else {
                                        Text((c.quality == nil ? "" : "about ") + SavedFilms.bytes(c.size)).foregroundStyle(.secondary).monospacedDigit()
                                    }
                                }
                                .contentShape(Rectangle())
                            }
                            .disabled(busy != nil)
                            .accessibilityIdentifier("save-quality-\(c.quality ?? "original")")
                        }
                    } footer: {
                        if model.onMobileData && !model.saved.mobileData {
                            Text("It is saved once this phone is on Wi-Fi. Mobile data can be allowed in Profile, Saved.")
                        }
                    }
                } else if error == nil {
                    ProgressView().frame(maxWidth: .infinity)
                }
                if let error { Text(error).foregroundStyle(.red).accessibilityIdentifier("save-error") }
            }
            .buttonStyle(.plain)
            .navigationTitle("Save offline")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } } }
        }
        .presentationDetents([.medium, .large])
        .task {
            guard answer == nil else { return }
            do { answer = try await ask(nil) } catch is CancellationError {} catch { self.error = Self.words(error) }
        }
    }

    private func ask(_ quality: String?) async throws -> SaveOut {
        try await model.saved.ask(media: target.media, tmdbId: target.tmdbId, season: target.season, episode: target.episode, quality: quality)
    }

    private func choose(_ c: SaveChoice, _ original: SaveOut) async {
        busy = c.id
        error = nil
        defer { busy = nil }
        do {
            let s = c.quality == nil ? original : try await ask(c.quality)
            if let no = model.saved.noRoom(size: s.sizeBytes, parts: s.parts) { error = no; return }
            try model.saved.add(s, target, quality: c.quality)
            UIImpactFeedbackGenerator(style: .light).impactOccurred()
            dismiss()
        } catch is CancellationError {
        } catch { self.error = SavedShelf.isFull(error) ? SavedFilms.full : Self.words(error) }
    }

    private static func words(_ e: Error) -> String { (e as? APIError)?.message ?? e.localizedDescription }
}

/// Saved: this profile's films and episodes on this phone, with or without
/// a connection.
struct SavedView: View {
    @Environment(AppModel.self) private var model
    @State private var search = ""
    @State private var page = 0
    @State private var removing: SavedCopy?
    @State private var starting: Start?

    /// A play that can go on from a place or start over.
    struct Start { var copy: SavedCopy; var at: Double }
    private static let perPage = 20

    var body: some View {
        let mine = model.saved.mine
        let found = Self.find(search, in: mine)
        let pages = max(1, (found.count + Self.perPage - 1) / Self.perPage)
        let now = min(page, pages - 1)
        let from = now * Self.perPage
        let shown = Array(found.dropFirst(from).prefix(Self.perPage))
        List {
            Section {
                Toggle("Use mobile data", isOn: Binding(get: { model.saved.mobileData }, set: { model.saved.setMobileData($0) }))
                    .accessibilityIdentifier("saved-mobile")
            } footer: {
                Text(model.saved.mobileData ? "Films are saved over Wi-Fi and mobile data." : "Films are saved over Wi-Fi only.")
            }
            if !shown.isEmpty {
                Section {
                    ForEach(shown) { row($0) }
                } footer: {
                    Text("\(SavedFilms.bytes(mine.reduce(0) { $0 + $1.have })) used on this phone")
                        .accessibilityIdentifier("saved-total")
                }
            }
            if pages > 1 {
                HStack {
                    Button("Previous") { page = now - 1 }.disabled(now == 0)
                    Spacer()
                    Text("\(from + 1)\u{2013}\(from + shown.count) of \(found.count)").foregroundStyle(.secondary).monospacedDigit()
                    Spacer()
                    Button("Next") { page = now + 1 }.disabled(now == pages - 1)
                }
                .buttonStyle(.borderless)
            }
        }
        .overlay {
            if mine.isEmpty {
                ContentUnavailableView("Nothing saved", systemImage: "arrow.down.to.line",
                                       description: Text("Save offline is on a film's page and beside each episode."))
            } else if found.isEmpty {
                ContentUnavailableView.search(text: search)
            }
        }
        .searchable(text: $search, prompt: "Search saved")
        .onChange(of: search) { page = 0 }
        .navigationTitle("Saved")
        .navigationBarTitleDisplayMode(.inline)
        .confirmationDialog(removing.map { "Remove \(Self.name($0)) from this phone?" } ?? "",
                            isPresented: Binding(get: { removing != nil }, set: { if !$0 { removing = nil } }), titleVisibility: .visible, presenting: removing) { c in
            Button("Remove", role: .destructive) { model.saved.remove(c.id) }
            Button("Keep", role: .cancel) {}
        }
        .confirmationDialog(starting.map { Self.name($0.copy) } ?? "",
                            isPresented: Binding(get: { starting != nil }, set: { if !$0 { starting = nil } }), titleVisibility: .visible, presenting: starting) { s in
            Button("Resume \(Words.clock(s.at))") { play(s.copy, at: s.at) }
            Button("Start over") { play(s.copy, at: nil) }
            Button("Cancel", role: .cancel) {}
        }
    }

    /// By title, a show's episodes in their order.
    private static func find(_ search: String, in copies: [SavedCopy]) -> [SavedCopy] {
        let found = copies.filter { c in
            search.isEmpty || c.title.localizedStandardContains(search) || (c.episodeName ?? "").localizedStandardContains(search)
        }
        return found.sorted { a, b in
            if a.title != b.title { return a.title < b.title }
            if a.season != b.season { return (a.season ?? 0) < (b.season ?? 0) }
            return (a.episode ?? 0) < (b.episode ?? 0)
        }
    }

    private static func name(_ c: SavedCopy) -> String { c.episode.map { "\(c.title) S\(c.season ?? 0) · E\($0)" } ?? c.title }

    private func row(_ c: SavedCopy) -> some View {
        HStack(spacing: 12) {
            Button { Task { await open(c) } } label: {
                HStack(spacing: 12) {
                    picture(c)
                    VStack(alignment: .leading, spacing: 3) {
                        Text(c.title).font(.headline).lineLimit(2)
                        if let e = c.episode {
                            Text(["S\(c.season ?? 0) · E\(e)", c.episodeName].compactMap { $0 }.joined(separator: " · ")).font(.subheadline).lineLimit(1)
                        } else if let y = c.year {
                            Text(String(y)).font(.subheadline).foregroundStyle(.secondary)
                        }
                        Text(model.saved.line(c, model)).font(.caption).foregroundStyle(c.state == .failed ? .orange : .secondary).monospacedDigit()
                        if c.state == .saving {
                            ProgressView(value: c.id == model.saved.activeId ? Double(model.saved.percent) / 100 : c.share())
                        }
                    }
                    Spacer(minLength: 0)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityIdentifier("saved-\(c.media)-\(c.tmdbId)" + (c.episode.map { "-\(c.season ?? 0)-\($0)" } ?? ""))
            if c.state == .failed {
                Button { model.saved.retry(c.id) } label: { Image(systemName: "arrow.clockwise").frame(width: 36, height: 44) }
                    .buttonStyle(.borderless).accessibilityLabel("Try again")
            }
            Button { removing = c } label: { Image(systemName: c.state == .saving ? "xmark" : "trash").frame(width: 36, height: 44) }
                .buttonStyle(.borderless).foregroundStyle(.secondary)
                .accessibilityLabel(c.state == .saving ? "Cancel saving" : "Remove")
        }
    }

    @ViewBuilder private func picture(_ c: SavedCopy) -> some View {
        if c.media == "tv" {
            RemoteImage(path: c.still, size: "w300", width: 100, url: SavedFilms.picture(c, "still") ?? SavedFilms.picture(c, "backdrop"))
                .frame(width: 100, height: 56).clipShape(RoundedRectangle(cornerRadius: 8, style: .continuous))
        } else {
            RemoteImage(path: c.poster, width: 56, url: SavedFilms.picture(c, "poster"))
                .frame(width: 56, height: 84).clipShape(RoundedRectangle(cornerRadius: 8, style: .continuous))
        }
    }

    /// Plays a finished copy, asking first when it was stopped part way.
    private func open(_ c: SavedCopy) async {
        guard c.state == .done else { return }
        let at = await model.saved.place(c)
        if at >= 30 { starting = Start(copy: c, at: at) } else { play(c, at: nil) }
    }

    private func play(_ c: SavedCopy, at: Double?) {
        model.play = PlayRequest(media: c.media, tmdbId: c.tmdbId, season: c.season, episode: c.episode, fromStart: at == nil, startAt: at)
    }
}

/// On Home without a connection: the way to what can be watched all the same.
struct OfflineBanner: View {
    @Environment(AppModel.self) private var model

    var body: some View {
        if !model.online, model.saved.mine.contains(where: { $0.state == .done }) {
            NavigationLink(value: Route.saved) {
                HStack {
                    Label("No connection. Watch what's saved on this phone.", systemImage: "arrow.down.to.line").font(.subheadline.weight(.semibold))
                    Spacer()
                    Image(systemName: "chevron.right").font(.caption.weight(.bold)).foregroundStyle(.tertiary)
                }
                .padding(14)
                .background(Color(.secondarySystemGroupedBackground), in: RoundedRectangle(cornerRadius: 14, style: .continuous))
            }
            .buttonStyle(.plain)
            .padding(.horizontal)
            .padding(.bottom, 8)
            .accessibilityIdentifier("home-saved")
        }
    }
}
