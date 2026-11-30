import ProjectDescription

let tuist = Tuist(
    project: .tuist(
        generationOptions: .options(
            includeGenerateScheme: false,
            manifestEnvironment: ["AMGI_DIAGNOSTICS", "AMGI_FREE_TIER", "AMGI_BUNDLE_PREFIX"]
        )
    )
)
