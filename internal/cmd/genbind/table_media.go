package main

// mediaSpecs bind packages whose source implementations hit host PRNG,
// architecture-specific hashing, or compression internals. Keeping the table
// entries beside those constraints keeps the generated table focused on
// mechanical bindings.
var mediaSpecs = []spec{
	{Path: "hash/crc32", File: "hash_crc32", Dir: "internal/stdlib/crc32",
		// Table is an array type, not a plain struct/basic type the
		// generator can represent; the installer adds its host facade.
		Skip: map[string]bool{"Table": true}},
	{Path: "math/rand", File: "math_rand", Dir: "internal/stdlib/mrand",
		// Read writes through its byte slice; Source and Source64 are
		// interfaces rather than named basics. Rand and Zipf stay useful
		// through New/NewZipf host values even without type literals.
		Skip: map[string]bool{"Read": true, "Source": true, "Source64": true, "Rand": true, "Zipf": true}},
	{Path: "image/color", File: "image_color", Dir: "internal/stdlib/color",
		// Color and Model are interfaces; Palette is a slice type. The
		// installer adds these shapes beside the generated entries.
		Skip: map[string]bool{"Color": true, "Model": true, "Palette": true}},
	{Path: "image/png", File: "image_png", Dir: "internal/stdlib/png",
		// EncoderBufferPool is an interface; the installer adds its
		// method-requirement facade beside the generated entries.
		Skip: map[string]bool{"EncoderBufferPool": true}},
	{Path: "encoding/csv", File: "encoding_csv", Dir: "internal/stdlib/csv",
		// the constructors adapt a script reader or writer.
		Skip: map[string]bool{"NewReader": true, "NewWriter": true}},
	{Path: "compress/flate", File: "compress_flate", Dir: "internal/stdlib/flate",
		// Reader and Resetter are interfaces, the error types need their
		// host scalar, and the constructors adapt a script reader or writer.
		Skip: map[string]bool{"Reader": true, "Resetter": true, "CorruptInputError": true, "InternalError": true,
			"NewReader": true, "NewReaderDict": true, "NewWriter": true, "NewWriterDict": true}},
}
