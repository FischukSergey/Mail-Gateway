package domain

// CheckpointVersion — текущая схема файла состояния Sprint 0.
const CheckpointVersion = 1

// Checkpoint хранит курсор без логина и содержимого писем.
type Checkpoint struct {
	Version     int    `json:"version"`
	Account     string `json:"account"`
	Folder      string `json:"folder"`
	UIDValidity uint32 `json:"uidvalidity"`
	LastUID     uint32 `json:"last_uid"`
}
