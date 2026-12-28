package domain

// AnnualReport is a published annual report. title is built by the API
// ("Výroční zpráva {year}", with lang=en "Annual report {year}"). file_url is absolute (PUBLIC_FILES_BASE_URL +
// key) and opens the PDF inline.
type AnnualReport struct {
	ID            string `json:"id" example:"7"`
	Year          int    `json:"year" example:"2024"`
	Title         string `json:"title" example:"Výroční zpráva 2024"`
	FileURL       string `json:"file_url" example:"https://api.persefona.cz/files/annual-reports/7/0b8f2c1e-6d0a-4c3e-9a51-7f1d2e3c4b5a.pdf"`
	FileSizeBytes int64  `json:"file_size_bytes" example:"2457600"`
	PublishedAt   string `json:"published_at" example:"2026-01-02T03:04:05Z"`
} // @name AnnualReport

// AdminAnnualReport is the staff representation of a non-deleted annual
// report. Without a file, file_url and file_size_bytes are null; a draft has
// published_at null. file_url is the public address and works only while the
// report is published; staff open the file through
// GET /v1/admin/annual-reports/{id}/file.
type AdminAnnualReport struct {
	ID            string  `json:"id" example:"7"`
	Year          int     `json:"year" example:"2024"`
	Title         string  `json:"title" example:"Výroční zpráva 2024"`
	Status        string  `json:"status" enums:"draft,published" example:"draft"`
	FileURL       *string `json:"file_url" extensions:"x-nullable" example:"https://api.persefona.cz/files/annual-reports/7/0b8f2c1e-6d0a-4c3e-9a51-7f1d2e3c4b5a.pdf"`
	FileSizeBytes *int64  `json:"file_size_bytes" extensions:"x-nullable" example:"2457600"`
	PublishedAt   *string `json:"published_at" extensions:"x-nullable" example:"2026-01-02T03:04:05Z"`
	CreatedAt     string  `json:"created_at" example:"2026-01-02T03:04:05Z"`
	UpdatedAt     string  `json:"updated_at" example:"2026-01-02T03:04:05Z"`
} // @name AdminAnnualReport

// AnnualReportRequest creates a report or changes its year. year is required,
// from 1990 to the current year, and unique among non-deleted reports.
type AnnualReportRequest struct {
	Year *int `json:"year" minimum:"1990" example:"2024"`
} // @name AnnualReportRequest
