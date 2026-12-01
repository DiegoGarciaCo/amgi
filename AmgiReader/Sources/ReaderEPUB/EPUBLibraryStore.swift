//
//  EPUBLibraryStore.swift
//  ReaderEPUB
//
//  Created by Vladimir Gusev on 16.05.2026.
//

public import Foundation
public import Reader

/// Actor-owned on-disk library of imported EPUB books.
///
/// Layout under `rootDirectory`:
/// ```
/// index.json
/// {bookID}/
///   original.epub
///   extracted/ ...        (created by EPUBKit during parse)
///   cover.{ext}
/// ```
///
/// `books()` rebuilds `ReaderBook` values from the index plus the on-disk
/// extracted chapter URLs, without re-running the full EPUB parse each
/// time. Parsed books are cached in-memory between calls.
public actor EPUBLibraryStore {

    public enum StoreError: LocalizedError, Sendable {
        case bookNotFound
        case missingExtractedDirectory
        case importFailed(underlying: String)
        /// The picked file lives in iCloud (or another provider) and could
        /// not be downloaded — usually because the phone is offline.
        case notDownloaded(name: String, underlying: String)

        public var errorDescription: String? {
            switch self {
            case .bookNotFound:
                return "That book is no longer in the library."
            case .missingExtractedDirectory:
                return "The book's files are missing. Try importing it again."
            case let .importFailed(underlying):
                return "This file couldn't be opened as an EPUB. \(underlying)"
            case let .notDownloaded(name, underlying):
                return "\u{201C}\(name)\u{201D} isn't downloaded to this iPhone. Connect to the internet (or open it once in the Files app) and try again. \(underlying)"
            }
        }
    }

    private let rootDirectory: URL
    private var index: EPUBLibraryIndexFile
    private var bookCache: [String: ReaderBook] = [:]
    private var chapterURLCache: [String: [Int64: URL]] = [:]
    private var contentRootCache: [String: URL] = [:]
    private let parser = EPUBBookParser()

    public init(rootDirectory: URL? = nil) {
        let root: URL
        if let rootDirectory {
            root = rootDirectory
        } else {
            let support = FileManager.default.urls(
                for: .applicationSupportDirectory,
                in: .userDomainMask
            ).first!
            root = support.appendingPathComponent("Amgi/EPUBLibrary", isDirectory: true)
        }
        self.rootDirectory = root
        try? FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        self.index = Self.readIndex(at: root) ?? EPUBLibraryIndexFile()
    }

    // MARK: - Public API

    public func importEPUB(from sourceURL: URL) async throws -> ReaderBook {
        let needsScope = sourceURL.isFileURL && sourceURL.startAccessingSecurityScopedResource()
        defer { if needsScope { sourceURL.stopAccessingSecurityScopedResource() } }

        // Copy the picked file into our own staging area first. A coordinated
        // read makes iCloud / File Provider download the file if it is only a
        // placeholder; a plain read fails on those (often while offline).
        let staging = rootDirectory.appendingPathComponent(".staging-\(UUID().uuidString)")
        defer { try? FileManager.default.removeItem(at: staging) }
        try Self.coordinatedCopy(from: sourceURL, to: staging)

        let bookID: String
        do {
            bookID = try EPUBBookParser.deriveBookID(forFileAt: staging)
        } catch {
            throw StoreError.importFailed(underlying: error.localizedDescription)
        }

        let bookDir = rootDirectory.appendingPathComponent(bookID, isDirectory: true)
        try FileManager.default.createDirectory(at: bookDir, withIntermediateDirectories: true)

        // `original.epub` is a zip file normally, or a folder for EPUBs
        // exported from Apple Books. EPUBKit reads both.
        let copiedEPUB = bookDir.appendingPathComponent("original.epub")
        if FileManager.default.fileExists(atPath: copiedEPUB.path) {
            try? FileManager.default.removeItem(at: copiedEPUB)
        }
        try FileManager.default.moveItem(at: staging, to: copiedEPUB)

        let parsed: ParsedEPUBBook
        do {
            parsed = try await parser.parse(
                fileURL: copiedEPUB,
                fallbackTitle: sourceURL.deletingPathExtension().lastPathComponent
            )
        } catch {
            throw StoreError.importFailed(underlying: error.localizedDescription)
        }

        var coverRelative: String?
        if let coverURL = parsed.coverImageURL,
           FileManager.default.fileExists(atPath: coverURL.path) {
            let ext = coverURL.pathExtension.isEmpty ? "img" : coverURL.pathExtension
            let dest = bookDir.appendingPathComponent("cover.\(ext)")
            if FileManager.default.fileExists(atPath: dest.path) {
                try? FileManager.default.removeItem(at: dest)
            }
            do {
                try FileManager.default.copyItem(at: coverURL, to: dest)
                coverRelative = "\(bookID)/cover.\(ext)"
            } catch {
                coverRelative = nil
            }
        }

        let entry = EPUBLibraryIndexEntry(
            bookID: bookID,
            title: parsed.book.title,
            author: parsed.book.author,
            coverRelativePath: coverRelative,
            language: parsed.language,
            pageCount: parsed.pageCount
        )

        if let existing = index.entries.firstIndex(where: { $0.bookID == bookID }) {
            index.entries[existing] = entry
        } else {
            index.entries.append(entry)
        }
        try writeIndex()

        bookCache[bookID] = parsed.book
        chapterURLCache[bookID] = parsed.chapterContentURLs
        contentRootCache[bookID] = parsed.contentDirectory
        return parsed.book
    }

    public func books() async -> [ReaderBook] {
        var out: [ReaderBook] = []
        out.reserveCapacity(index.entries.count)
        for entry in index.entries {
            if let cached = bookCache[entry.bookID] {
                out.append(cached)
                continue
            }
            if let rebuilt = await rebuildBook(from: entry) {
                bookCache[entry.bookID] = rebuilt
                out.append(rebuilt)
            }
        }
        return out
    }

    public func delete(bookID: String) async throws {
        guard let idx = index.entries.firstIndex(where: { $0.bookID == bookID }) else {
            throw StoreError.bookNotFound
        }
        let bookDir = rootDirectory.appendingPathComponent(bookID, isDirectory: true)
        try? FileManager.default.removeItem(at: bookDir)
        index.entries.remove(at: idx)
        bookCache.removeValue(forKey: bookID)
        chapterURLCache.removeValue(forKey: bookID)
        contentRootCache.removeValue(forKey: bookID)
        try writeIndex()
    }

    public func contentURL(bookID: String, chapterID: Int64) async -> URL? {
        if let map = chapterURLCache[bookID], let url = map[chapterID] {
            return url
        }
        guard let entry = index.entries.first(where: { $0.bookID == bookID }) else { return nil }
        _ = await rebuildBook(from: entry)
        return chapterURLCache[bookID]?[chapterID]
    }

    /// The book's content root (the OPF directory). WebViews are granted
    /// read access to this rather than to the chapter file's own parent, so
    /// a chapter in `OEBPS/Text/` can still load `OEBPS/Styles/` and
    /// `OEBPS/Images/`.
    public func contentRootURL(bookID: String) async -> URL? {
        if let root = contentRootCache[bookID] { return root }
        guard let entry = index.entries.first(where: { $0.bookID == bookID }) else { return nil }
        _ = await rebuildBook(from: entry)
        return contentRootCache[bookID]
    }

    public func coverURL(bookID: String) async -> URL? {
        guard let entry = index.entries.first(where: { $0.bookID == bookID }),
              let rel = entry.coverRelativePath else { return nil }
        let url = rootDirectory.appendingPathComponent(rel)
        return FileManager.default.fileExists(atPath: url.path) ? url : nil
    }

    // MARK: - Internals

    /// Re-parse the on-disk EPUB to recover chapter HTML URLs. We keep
    /// `original.epub` so EPUBKit can re-extract on demand; the resulting
    /// extracted directory is owned by EPUBKit's temp space, which is fine
    /// for read-only access during a session.
    private func rebuildBook(from entry: EPUBLibraryIndexEntry) async -> ReaderBook? {
        let epubURL = rootDirectory
            .appendingPathComponent(entry.bookID, isDirectory: true)
            .appendingPathComponent("original.epub")
        guard FileManager.default.fileExists(atPath: epubURL.path) else { return nil }
        do {
            let parsed = try await parser.parse(fileURL: epubURL, fallbackTitle: entry.title)
            chapterURLCache[entry.bookID] = parsed.chapterContentURLs
            contentRootCache[entry.bookID] = parsed.contentDirectory
            return parsed.book
        } catch {
            return nil
        }
    }

    /// Copy `source` to `destination` under an `NSFileCoordinator` read,
    /// which downloads cloud placeholders and handles folder packages.
    private static func coordinatedCopy(from source: URL, to destination: URL) throws {
        let name = source.lastPathComponent
        var coordinationError: NSError?
        var copyError: (any Error)?
        NSFileCoordinator().coordinate(readingItemAt: source, options: [], error: &coordinationError) { readURL in
            do {
                try FileManager.default.copyItem(at: readURL, to: destination)
            } catch {
                copyError = error
            }
        }
        if let error = coordinationError ?? copyError {
            let ns = error as NSError
            let notLocal = (ns.domain == NSCocoaErrorDomain
                && [NSFileReadNoSuchFileError, NSFileReadUnknownError, NSUbiquitousFileUnavailableError].contains(ns.code))
                || ns.domain == NSURLErrorDomain
                || ns.domain == "NSFileProviderErrorDomain"
            if notLocal {
                throw StoreError.notDownloaded(name: name, underlying: ns.localizedDescription)
            }
            throw StoreError.importFailed(underlying: ns.localizedDescription)
        }
    }

    private func writeIndex() throws {
        let url = rootDirectory.appendingPathComponent("index.json")
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.prettyPrinted, .sortedKeys]
        encoder.dateEncodingStrategy = .iso8601
        let data = try encoder.encode(index)
        try data.write(to: url, options: .atomic)
    }

    private static func readIndex(at root: URL) -> EPUBLibraryIndexFile? {
        let url = root.appendingPathComponent("index.json")
        guard let data = try? Data(contentsOf: url) else { return nil }
        let decoder = JSONDecoder()
        decoder.dateDecodingStrategy = .iso8601
        return try? decoder.decode(EPUBLibraryIndexFile.self, from: data)
    }
}
