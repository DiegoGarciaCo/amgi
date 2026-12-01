//
//  EPUBBookParser.swift
//  ReaderEPUB
//
//  Created by Vladimir Gusev on 16.05.2026.
//

public import Foundation
internal import Reader
internal import CryptoKit
internal import EPUBKit

/// Typed errors raised by `EPUBBookParser`.
public enum EPUBParserError: LocalizedError, Sendable, Equatable {
    /// EPUBKit's `EPUBDocument(url:)` initializer returned nil. Most
    /// commonly this means the file is not a valid EPUB archive or the
    /// container/manifest is malformed.
    case cannotOpen
    /// EPUBKit rejected the file; carries its reason.
    case cannotOpenBecause(String)
    /// The EPUB parsed but its spine contained no usable items.
    case noSpine
    /// The publication metadata had no title; we refuse to create a
    /// titleless `ReaderBook` because the UI relies on it.
    case noTitle

    public var errorDescription: String? {
        switch self {
        case .cannotOpen: return "It isn't a valid EPUB archive (it may be damaged or DRM-protected)."
        case let .cannotOpenBecause(reason): return "It isn't a readable EPUB (\(reason))."
        case .noSpine: return "The book has no readable chapters."
        case .noTitle: return "The book has no title in its metadata."
        }
    }
}

/// Public, actor-isolated EPUB parser.
///
/// Wraps EPUBKit's synchronous parser in an `async` API and translates
/// the result into Reader's domain types. No EPUBKit type ever
/// escapes this module — callers see only `ParsedEPUBBook`, which is
/// composed of pure-Swift / Reader values.
public actor EPUBBookParser {

    public init() {}

    /// Parse the EPUB at `fileURL` into a `ParsedEPUBBook`.
    ///
    /// The `bookID` is derived as `"epub-" + sha1HexOfFileBytes` so
    /// re-importing the same file is idempotent. Chapter content URLs
    /// point at files inside EPUBKit's extracted directory
    /// (`EPUBDocument.directory`) — callers must keep that directory
    /// alive for as long as they intend to read chapters.
    /// - Parameter fallbackTitle: used when the metadata has no title
    ///   (typically the picked file's name), so such books still import.
    public func parse(fileURL: URL, fallbackTitle: String? = nil) async throws -> ParsedEPUBBook {
        let document: EPUBDocument
        do {
            document = try EPUBParser().parse(documentAt: fileURL)
        } catch {
            // Keep EPUBKit's reason (unzip failed, container.xml missing, …)
            // instead of collapsing everything into "cannot open".
            throw EPUBParserError.cannotOpenBecause(error.localizedDescription)
        }
        let metadataTitle = document.title?.trimmingCharacters(in: .whitespacesAndNewlines)
        let fallback = fallbackTitle?.trimmingCharacters(in: .whitespacesAndNewlines)
        guard let title = [metadataTitle, fallback].compactMap({ $0 }).first(where: { !$0.isEmpty }) else {
            throw EPUBParserError.noTitle
        }
        guard !document.spine.items.isEmpty else {
            throw EPUBParserError.noSpine
        }

        let bookID = try Self.deriveBookID(forFileAt: fileURL)
        let language = document.metadata.language
        let author = document.metadata.creator?.name.flatMap {
            $0.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ? nil : $0
        }

        let mapped = EPUBChapterMapper.map(
            bookID: bookID,
            bookTitle: title,
            language: language,
            spine: document.spine,
            manifest: document.manifest,
            tableOfContents: document.tableOfContents,
            contentDirectory: document.contentDirectory
        )

        let coverURL = document.cover
        let coverPath = coverURL?.path

        let book = ReaderBook(
            id: bookID,
            title: title,
            author: author,
            coverImagePath: coverPath,
            language: language,
            chapters: mapped.chapters,
            pageCount: mapped.totalPageEstimate,
            source: .epub(localURL: fileURL)
        )

        return ParsedEPUBBook(
            book: book,
            chapterContentURLs: mapped.chapterContentURLs,
            contentDirectory: document.contentDirectory,
            coverImageURL: coverURL,
            language: language,
            pageCount: mapped.totalPageEstimate
        )
    }

    /// SHA-1 of file bytes, hex-encoded, prefixed with `"epub-"`.
    ///
    /// SHA-1 is intentional here — we need a stable content-addressable
    /// ID across imports, not a cryptographic guarantee. The 160-bit
    /// space is more than sufficient for collision avoidance across a
    /// personal EPUB library.
    ///
    /// A folder EPUB (Apple Books exports these) hashes every file's
    /// relative path and bytes in sorted order, so the ID does not depend
    /// on where the folder sits.
    static func deriveBookID(forFileAt fileURL: URL) throws -> String {
        var isDirectory: ObjCBool = false
        FileManager.default.fileExists(atPath: fileURL.path, isDirectory: &isDirectory)
        let hex: String
        if isDirectory.boolValue {
            var hasher = Insecure.SHA1()
            let base = fileURL.standardizedFileURL.resolvingSymlinksInPath().path
            let enumerator = FileManager.default.enumerator(
                at: fileURL,
                includingPropertiesForKeys: [.isRegularFileKey]
            )
            var files: [(String, URL)] = []
            while let item = enumerator?.nextObject() as? URL {
                guard (try? item.resourceValues(forKeys: [.isRegularFileKey]))?.isRegularFile == true else { continue }
                var rel = item.standardizedFileURL.resolvingSymlinksInPath().path
                if rel.hasPrefix(base) { rel.removeFirst(base.count) }
                files.append((rel, item))
            }
            for (rel, url) in files.sorted(by: { $0.0 < $1.0 }) {
                hasher.update(data: Data(rel.utf8))
                hasher.update(data: try Data(contentsOf: url, options: [.mappedIfSafe]))
            }
            hex = hasher.finalize().map { String(format: "%02x", $0) }.joined()
        } else {
            let data = try Data(contentsOf: fileURL, options: [.mappedIfSafe])
            hex = Insecure.SHA1.hash(data: data).map { String(format: "%02x", $0) }.joined()
        }
        return "epub-" + hex
    }
}
